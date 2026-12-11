// SPDX-License-Identifier: BSD-3-Clause

package domain

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	// MinGroupNameLength is the minimum rune length for campaign Group names
	// aligned with docs/api/openapi/edge-auth-groups-v1.yaml.
	MinGroupNameLength = 3

	// MaxGroupNameLength is the maximum rune length for campaign Group names
	// aligned with docs/api/openapi/edge-auth-groups-v1.yaml.
	MaxGroupNameLength = 100

	// MaxGroupReasonLength bounds optional archival and removal audit notes.
	MaxGroupReasonLength = 500

	// MaxGMPrivateNotesLength bounds optional Tier 3 field-encrypted GM campaign notes.
	MaxGMPrivateNotesLength = 1000

	// MinSimYear is the minimum accepted four-digit simulated calendar year.
	MinSimYear = 1

	// MaxSimYear is the maximum accepted four-digit simulated calendar year.
	MaxSimYear = 9999

	// SimulationConfigSchemaVersionV1 identifies the v1 GROUP.simulation_config JSONB schema.
	SimulationConfigSchemaVersionV1 = "v1"

	// DefaultTickRateSimYearsPer24h is PrincessPink's default simulation speed
	// (1 simulated year = 24 real hours; Concept §2.2).
	DefaultTickRateSimYearsPer24h = 1.0

	// MinTickRateSimYearsPer24h is the slowest permitted Group simulation clock speed.
	MinTickRateSimYearsPer24h = 0.01

	// MaxTickRateSimYearsPer24h is the fastest permitted Group simulation clock speed.
	MaxTickRateSimYearsPer24h = 365.0

	// MinPrenatalLossRiskMultiplier is the lower physiological guardrail for prenatal loss calibration.
	MinPrenatalLossRiskMultiplier = 0.25

	// MaxPrenatalLossRiskMultiplier is the upper physiological guardrail for prenatal loss calibration.
	MaxPrenatalLossRiskMultiplier = 2.0

	// MinPlayableAdultAgeYears enforces the adult-age floor for Player founders and NPC claims.
	MinPlayableAdultAgeYears = 18

	// MaxCharacterAgeYears bounds configured starting or playable age ceilings.
	MaxCharacterAgeYears = 100
)

// SimDate represents an unambiguous simulated calendar date without timezone
// ambiguity, corresponding to the mandatory dd/MM/YYYY start-date input that
// always initializes sim-clock at 00:00 h (ADR-0010, Concept §2.2).
type SimDate struct {
	// Year is the four-digit calendar year in [1, 9999].
	Year int

	// Month is the calendar month in [1, 12].
	Month int

	// Day is the calendar day of month valid for Year and Month (including leap years).
	Day int
}

// Validate checks that d represents a real Gregorian calendar date in
// [0001-01-01, 9999-12-31], rejecting impossible dates such as 31/02/1920.
func (d SimDate) Validate() error {
	if d.Year < MinSimYear || d.Year > MaxSimYear {
		return fmt.Errorf("%w: sim_date year must be in [%d, %d] (got %d)", ErrInvalidArgument, MinSimYear, MaxSimYear, d.Year)
	}
	if d.Month < 1 || d.Month > 12 {
		return fmt.Errorf("%w: sim_date month must be in [1, 12] (got %d)", ErrInvalidArgument, d.Month)
	}
	if d.Day < 1 || d.Day > 31 {
		return fmt.Errorf("%w: sim_date day must be in [1, 31] (got %d)", ErrInvalidArgument, d.Day)
	}
	t := time.Date(d.Year, time.Month(d.Month), d.Day, 0, 0, 0, 0, time.UTC)
	if t.Year() != d.Year || int(t.Month()) != d.Month || t.Day() != d.Day {
		return fmt.Errorf("%w: invalid calendar date %02d/%02d/%04d", ErrInvalidArgument, d.Day, d.Month, d.Year)
	}
	return nil
}

// FormatDDMMYYYY formats d in PrincessPink's canonical dd/MM/YYYY start-date layout.
func (d SimDate) FormatDDMMYYYY() string {
	return fmt.Sprintf("%02d/%02d/%04d", d.Day, d.Month, d.Year)
}

// FormatISO formats d as YYYY-MM-DD for PostgreSQL DATE binding and zero-PII audit logs.
func (d SimDate) FormatISO() string {
	return fmt.Sprintf("%04d-%02d-%02d", d.Year, d.Month, d.Day)
}

// TimeUTC converts d to 00:00:00 UTC on that simulated calendar date.
func (d SimDate) TimeUTC() time.Time {
	return time.Date(d.Year, time.Month(d.Month), d.Day, 0, 0, 0, 0, time.UTC)
}

// SimDateFromTime extracts a calendar [SimDate] from the UTC date component of t.
func SimDateFromTime(t time.Time) SimDate {
	u := t.UTC()
	return SimDate{
		Year:  u.Year(),
		Month: int(u.Month()),
		Day:   u.Day(),
	}
}

// ParseSimDateDDMMYYYY strictly parses a dd/MM/YYYY calendar date string and
// validates that it represents a real calendar date.
func ParseSimDateDDMMYYYY(raw string) (SimDate, error) {
	trimmed := strings.TrimSpace(raw)
	if len(trimmed) != 10 || trimmed[2] != '/' || trimmed[5] != '/' {
		return SimDate{}, fmt.Errorf("%w: sim_start_date must match dd/MM/YYYY", ErrInvalidArgument)
	}
	day, err := strconv.Atoi(trimmed[0:2])
	if err != nil {
		return SimDate{}, fmt.Errorf("%w: invalid sim_start_date day", ErrInvalidArgument)
	}
	month, err := strconv.Atoi(trimmed[3:5])
	if err != nil {
		return SimDate{}, fmt.Errorf("%w: invalid sim_start_date month", ErrInvalidArgument)
	}
	year, err := strconv.Atoi(trimmed[6:10])
	if err != nil {
		return SimDate{}, fmt.Errorf("%w: invalid sim_start_date year", ErrInvalidArgument)
	}
	d := SimDate{Year: year, Month: month, Day: day}
	if err := d.Validate(); err != nil {
		return SimDate{}, err
	}
	return d, nil
}

// DiscoveryMode controls progressive clinical fog-of-war visibility for a Group
// (Concept §2.9.2).
type DiscoveryMode string

const (
	// DiscoveryModeRealisticFog conceals subclinical conceptions and unrevealed
	// internal states until observable cues emerge (default).
	DiscoveryModeRealisticFog DiscoveryMode = "REALISTIC_FOG"

	// DiscoveryModeClinicalTransparent exposes clinical state directly to Players.
	DiscoveryModeClinicalTransparent DiscoveryMode = "CLINICAL_TRANSPARENT"
)

// IsValid reports whether m is a defined [DiscoveryMode].
func (m DiscoveryMode) IsValid() bool {
	return m == DiscoveryModeRealisticFog || m == DiscoveryModeClinicalTransparent
}

// PrenatalCareTier models population-level clinical prenatal care calibration
// for sim-prenatal-loss (Concept §2.6).
type PrenatalCareTier string

const (
	// PrenatalCareTierHistorical represents pre-modern baseline care without RhIg prophylaxis.
	PrenatalCareTierHistorical PrenatalCareTier = "HISTORICAL"

	// PrenatalCareTierStandard represents standard modern clinical prenatal care (default).
	PrenatalCareTierStandard PrenatalCareTier = "STANDARD"

	// PrenatalCareTierAdvanced represents comprehensive modern screening and prophylaxis.
	PrenatalCareTierAdvanced PrenatalCareTier = "ADVANCED"
)

// IsValid reports whether t is a defined [PrenatalCareTier].
func (t PrenatalCareTier) IsValid() bool {
	return t == PrenatalCareTierHistorical || t == PrenatalCareTierStandard || t == PrenatalCareTierAdvanced
}

// PrenatalLossConfig configures natural prenatal loss evaluation for a Group
// (default enabled per Concept §2.6).
type PrenatalLossConfig struct {
	// Enabled enables or disables sim-prenatal-loss evaluation (default true).
	Enabled bool `json:"enabled"`

	// PrenatalCareTier selects HISTORICAL, STANDARD (default), or ADVANCED care.
	PrenatalCareTier PrenatalCareTier `json:"prenatal_care_tier"`

	// RiskMultiplier calibrates baseline hazards within [0.25, 2.0] (default 1.0).
	RiskMultiplier float64 `json:"risk_multiplier"`

	// TrackPreImplantationLoss controls subclinical CONCEIVED -> DECEASED evaluation (default true).
	TrackPreImplantationLoss bool `json:"track_pre_implantation_loss"`
}

// WeightAdjustmentConfig bounds GM role-play weight_kg adjustments inside a
// LIVE_PRIMARY Group (Concept §2.4).
type WeightAdjustmentConfig struct {
	// MinBMI sets the lowest physiological BMI permitted for GM adjustments ([14.0, 22.0]).
	MinBMI float64 `json:"min_bmi"`

	// MaxBMI sets the highest physiological BMI permitted for GM adjustments ([25.0, 55.0]).
	MaxBMI float64 `json:"max_bmi"`

	// MaxDeltaKg bounds maximum kilogram shift per single adjustment ((0, 15.0]).
	MaxDeltaKg float64 `json:"max_delta_kg"`

	// MaxDeltaPct bounds maximum percentage shift per single adjustment ((0, 25.0]).
	MaxDeltaPct float64 `json:"max_delta_pct"`

	// CooldownSimDays bounds simulated days between GM weight adjustments ([0, 365]).
	CooldownSimDays int `json:"cooldown_sim_days"`
}

// HealthAdjustmentConfig bounds GM role-play health-indicator adjustments inside
// a LIVE_PRIMARY Group (Concept §2.4).
type HealthAdjustmentConfig struct {
	// MaxTierShiftPerAdjustment bounds categorical tier shift per adjustment ([1, 2]).
	MaxTierShiftPerAdjustment int `json:"max_tier_shift_per_adjustment"`

	// CooldownSimDays bounds simulated days between GM health adjustments ([0, 365]).
	CooldownSimDays int `json:"cooldown_sim_days"`
}

// CharacterGenerationConfig bounds GM NPC and Player group-join parentless
// founder generation inside a Group (Concept §2.7).
type CharacterGenerationConfig struct {
	// MaxGMNPCs caps total GM_NPC characters generated for this Group ([0, 500]).
	MaxGMNPCs int `json:"max_gm_npcs"`

	// MaxBatchSize caps characters generated per single GM batch request ([1, 50]).
	MaxBatchSize int `json:"max_batch_size"`

	// NPCMinAgeYears sets the minimum starting age for GM_NPC generation ([0, 100]).
	NPCMinAgeYears int `json:"npc_min_age_years"`

	// NPCMaxAgeYears sets the maximum starting age for GM_NPC generation ([1, 100]).
	NPCMaxAgeYears int `json:"npc_max_age_years"`

	// AllowPlayerGenerationOnJoin permits PLAYER_GROUP_JOIN fallback creation (default true).
	AllowPlayerGenerationOnJoin bool `json:"allow_player_generation_on_join"`

	// RequireNoEraAliveCharacter enforces zero era-alive owned PCs before PLAYER_GROUP_JOIN (default true).
	RequireNoEraAliveCharacter bool `json:"require_no_era_alive_character"`

	// PlayerMinStartingAgeYears sets the minimum starting adult age for Player founders ([18, 65]).
	PlayerMinStartingAgeYears int `json:"player_min_starting_age_years"`

	// PlayerMaxStartingAgeYears sets the maximum starting adult age for Player founders ([18, 80]).
	PlayerMaxStartingAgeYears int `json:"player_max_starting_age_years"`

	// MaxPlayerGeneratedPerGroup caps PLAYER_GROUP_JOIN creations per Player in this Group ([1, 5]).
	MaxPlayerGeneratedPerGroup int `json:"max_player_generated_per_group"`
}

// NPCOwnershipClaimConfig governs unowned NPC takeover eligibility and GM
// sign-off requirements for a Group (Concept §2.8.5).
type NPCOwnershipClaimConfig struct {
	// Enabled permits Players lacking an era-alive PC to claim an eligible unowned NPC (default true).
	Enabled bool `json:"enabled"`

	// RequireGMApproval requires explicit managing-GM sign-off via ApproveNpcOwnershipClaim (default false).
	RequireGMApproval bool `json:"require_gm_approval"`

	// AllowSameGroupGMNPC controls whether GM_NPC characters generated in this Group may be claimed (default false).
	AllowSameGroupGMNPC bool `json:"allow_same_group_gm_npc"`

	// MinPlayableAgeYears bounds minimum playable age for claimed NPCs ([18, 80]).
	MinPlayableAgeYears int `json:"min_playable_age_years"`

	// MaxPlayableAgeYears bounds maximum playable age for claimed NPCs ([18, 100]).
	MaxPlayableAgeYears int `json:"max_playable_age_years"`

	// AllowedCreationSources restricts claimable unowned NPCs to a subset of {SYSTEM_SEED, GM_NPC, CONCEPTION}.
	AllowedCreationSources []string `json:"allowed_creation_sources"`
}

// RoleplayEventsConfig bounds GM-initiated role-play event pacing inside a
// Group (Concept §2.9.1).
type RoleplayEventsConfig struct {
	// Enabled enables GM-initiated sim-roleplay events for the Group (default true).
	Enabled bool `json:"enabled"`

	// MaxEventsPerSimMonth caps GM role-play events per simulated month ([0, 100]).
	MaxEventsPerSimMonth int `json:"max_events_per_sim_month"`

	// CooldownSimHours enforces minimum simulated hours between GM role-play events ([0, 720]).
	CooldownSimHours int `json:"cooldown_sim_hours"`

	// AllowPlayerEmergencyContraception permits Player-initiated emergency contraception in STANDARD/ADVANCED tiers (default true).
	AllowPlayerEmergencyContraception bool `json:"allow_player_emergency_contraception"`
}

// SimulationConfig is the validated, versioned JSONB configuration stored in
// user_admin.groups.simulation_config (ADR-0010, ADR-0024, Concept §2.2–§2.9).
//
// When GMPrivateNotes is non-empty, the repository seals "/gm_private_notes"
// using Tier 3 field-level _ppenc AEAD envelopes while keeping all structural
// campaign settings queryable via PostgreSQL 19 SQL/JSON functions.
type SimulationConfig struct {
	// SchemaVersion identifies the configuration schema revision (currently "v1").
	SchemaVersion string `json:"schema_version"`

	// TickRateSimYearsPer24h configures sim-clock speed (default 1.0 = 1 sim year per 24 real hours).
	TickRateSimYearsPer24h float64 `json:"tick_rate_sim_years_per_24h"`

	// DiscoveryMode selects REALISTIC_FOG (default) or CLINICAL_TRANSPARENT.
	DiscoveryMode DiscoveryMode `json:"discovery_mode"`

	// CommunityVisibility enables opt-in authenticated /portal/almanacs publication (default false).
	CommunityVisibility bool `json:"community_visibility"`

	// PrenatalLoss configures natural prenatal loss evaluation (enabled by default).
	PrenatalLoss PrenatalLossConfig `json:"prenatal_loss"`

	// WeightAdjustment bounds GM role-play weight adjustments.
	WeightAdjustment WeightAdjustmentConfig `json:"weight_adjustment"`

	// HealthAdjustment bounds GM role-play health adjustments.
	HealthAdjustment HealthAdjustmentConfig `json:"health_adjustment"`

	// CharacterGeneration bounds GM NPC and Player group-join founder generation.
	CharacterGeneration CharacterGenerationConfig `json:"character_generation"`

	// NPCOwnershipClaim configures Player unowned-NPC takeover rules.
	NPCOwnershipClaim NPCOwnershipClaimConfig `json:"npc_ownership_claim"`

	// RoleplayEvents bounds GM-initiated role-play event pacing.
	RoleplayEvents RoleplayEventsConfig `json:"roleplay_events"`

	// GMPrivateNotes holds optional managing-GM campaign notes sealed at rest
	// via Tier 3 _ppenc JSONB field encryption and never exposed to Players.
	GMPrivateNotes string `json:"gm_private_notes,omitempty"`
}

// DefaultSimulationConfig returns PrincessPink's scientifically calibrated,
// privacy-by-default campaign configuration (tick rate 1 sim year = 24h,
// prenatal loss enabled, REALISTIC_FOG discovery, community_visibility false).
func DefaultSimulationConfig() SimulationConfig {
	return SimulationConfig{
		SchemaVersion:          SimulationConfigSchemaVersionV1,
		TickRateSimYearsPer24h: DefaultTickRateSimYearsPer24h,
		DiscoveryMode:          DiscoveryModeRealisticFog,
		CommunityVisibility:    false,
		PrenatalLoss: PrenatalLossConfig{
			Enabled:                  true,
			PrenatalCareTier:         PrenatalCareTierStandard,
			RiskMultiplier:           1.0,
			TrackPreImplantationLoss: true,
		},
		WeightAdjustment: WeightAdjustmentConfig{
			MinBMI:          16.0,
			MaxBMI:          42.0,
			MaxDeltaKg:      5.0,
			MaxDeltaPct:     10.0,
			CooldownSimDays: 14,
		},
		HealthAdjustment: HealthAdjustmentConfig{
			MaxTierShiftPerAdjustment: 1,
			CooldownSimDays:           30,
		},
		CharacterGeneration: CharacterGenerationConfig{
			MaxGMNPCs:                   50,
			MaxBatchSize:                10,
			NPCMinAgeYears:              0,
			NPCMaxAgeYears:              85,
			AllowPlayerGenerationOnJoin: true,
			RequireNoEraAliveCharacter:  true,
			PlayerMinStartingAgeYears:   18,
			PlayerMaxStartingAgeYears:   35,
			MaxPlayerGeneratedPerGroup:  1,
		},
		NPCOwnershipClaim: NPCOwnershipClaimConfig{
			Enabled:                true,
			RequireGMApproval:      false,
			AllowSameGroupGMNPC:    false,
			MinPlayableAgeYears:    18,
			MaxPlayableAgeYears:    80,
			AllowedCreationSources: []string{"SYSTEM_SEED", "GM_NPC", "CONCEPTION"},
		},
		RoleplayEvents: RoleplayEventsConfig{
			Enabled:                           true,
			MaxEventsPerSimMonth:              12,
			CooldownSimHours:                  24,
			AllowPlayerEmergencyContraception: true,
		},
	}
}

// Validate enforces all scientific, physiological, safety, and schema bounds
// on c (ADR-0010, Concept §2.2–§2.9).
func (c SimulationConfig) Validate() error {
	if c.SchemaVersion != SimulationConfigSchemaVersionV1 {
		return fmt.Errorf("%w: simulation_config.schema_version must be %q", ErrInvalidArgument, SimulationConfigSchemaVersionV1)
	}
	if !isFiniteInRange(c.TickRateSimYearsPer24h, MinTickRateSimYearsPer24h, MaxTickRateSimYearsPer24h) {
		return fmt.Errorf("%w: tick_rate_sim_years_per_24h must be in [%.2f, %.1f]", ErrInvalidArgument, MinTickRateSimYearsPer24h, MaxTickRateSimYearsPer24h)
	}
	if !c.DiscoveryMode.IsValid() {
		return fmt.Errorf("%w: invalid discovery_mode %q", ErrInvalidArgument, c.DiscoveryMode)
	}
	if err := c.PrenatalLoss.validate(); err != nil {
		return err
	}
	if err := c.WeightAdjustment.validate(); err != nil {
		return err
	}
	if err := c.HealthAdjustment.validate(); err != nil {
		return err
	}
	if err := c.CharacterGeneration.validate(); err != nil {
		return err
	}
	if err := c.NPCOwnershipClaim.validate(); err != nil {
		return err
	}
	if err := c.RoleplayEvents.validate(); err != nil {
		return err
	}
	if c.GMPrivateNotes != "" {
		if _, err := ValidateBoundedSafeText("gm_private_notes", c.GMPrivateNotes, MaxGMPrivateNotesLength, true); err != nil {
			return err
		}
	}
	return nil
}

func (c PrenatalLossConfig) validate() error {
	if !c.PrenatalCareTier.IsValid() {
		return fmt.Errorf("%w: invalid prenatal_loss.prenatal_care_tier %q", ErrInvalidArgument, c.PrenatalCareTier)
	}
	if !isFiniteInRange(c.RiskMultiplier, MinPrenatalLossRiskMultiplier, MaxPrenatalLossRiskMultiplier) {
		return fmt.Errorf("%w: prenatal_loss.risk_multiplier must be in [%.2f, %.2f]", ErrInvalidArgument, MinPrenatalLossRiskMultiplier, MaxPrenatalLossRiskMultiplier)
	}
	return nil
}

func (c WeightAdjustmentConfig) validate() error {
	if !isFiniteInRange(c.MinBMI, 14.0, 22.0) {
		return fmt.Errorf("%w: weight_adjustment.min_bmi must be in [14.0, 22.0]", ErrInvalidArgument)
	}
	if !isFiniteInRange(c.MaxBMI, 25.0, 55.0) {
		return fmt.Errorf("%w: weight_adjustment.max_bmi must be in [25.0, 55.0]", ErrInvalidArgument)
	}
	if c.MinBMI >= c.MaxBMI {
		return fmt.Errorf("%w: weight_adjustment.min_bmi must be strictly less than max_bmi", ErrInvalidArgument)
	}
	if !isFiniteInRange(c.MaxDeltaKg, 0.1, 15.0) {
		return fmt.Errorf("%w: weight_adjustment.max_delta_kg must be in [0.1, 15.0]", ErrInvalidArgument)
	}
	if !isFiniteInRange(c.MaxDeltaPct, 0.5, 25.0) {
		return fmt.Errorf("%w: weight_adjustment.max_delta_pct must be in [0.5, 25.0]", ErrInvalidArgument)
	}
	if c.CooldownSimDays < 0 || c.CooldownSimDays > 365 {
		return fmt.Errorf("%w: weight_adjustment.cooldown_sim_days must be in [0, 365]", ErrInvalidArgument)
	}
	return nil
}

func (c HealthAdjustmentConfig) validate() error {
	if c.MaxTierShiftPerAdjustment < 1 || c.MaxTierShiftPerAdjustment > 2 {
		return fmt.Errorf("%w: health_adjustment.max_tier_shift_per_adjustment must be in [1, 2]", ErrInvalidArgument)
	}
	if c.CooldownSimDays < 0 || c.CooldownSimDays > 365 {
		return fmt.Errorf("%w: health_adjustment.cooldown_sim_days must be in [0, 365]", ErrInvalidArgument)
	}
	return nil
}

func (c CharacterGenerationConfig) validate() error {
	if c.MaxGMNPCs < 0 || c.MaxGMNPCs > 500 {
		return fmt.Errorf("%w: character_generation.max_gm_npcs must be in [0, 500]", ErrInvalidArgument)
	}
	if c.MaxBatchSize < 1 || c.MaxBatchSize > 50 {
		return fmt.Errorf("%w: character_generation.max_batch_size must be in [1, 50]", ErrInvalidArgument)
	}
	if c.MaxGMNPCs > 0 && c.MaxBatchSize > c.MaxGMNPCs {
		return fmt.Errorf("%w: character_generation.max_batch_size must not exceed max_gm_npcs", ErrInvalidArgument)
	}
	if c.NPCMinAgeYears < 0 || c.NPCMinAgeYears > MaxCharacterAgeYears {
		return fmt.Errorf("%w: character_generation.npc_min_age_years must be in [0, %d]", ErrInvalidArgument, MaxCharacterAgeYears)
	}
	if c.NPCMaxAgeYears < 1 || c.NPCMaxAgeYears > MaxCharacterAgeYears {
		return fmt.Errorf("%w: character_generation.npc_max_age_years must be in [1, %d]", ErrInvalidArgument, MaxCharacterAgeYears)
	}
	if c.NPCMinAgeYears > c.NPCMaxAgeYears {
		return fmt.Errorf("%w: character_generation.npc_min_age_years must not exceed npc_max_age_years", ErrInvalidArgument)
	}
	if c.PlayerMinStartingAgeYears < MinPlayableAdultAgeYears || c.PlayerMinStartingAgeYears > 65 {
		return fmt.Errorf("%w: character_generation.player_min_starting_age_years must be in [%d, 65]", ErrInvalidArgument, MinPlayableAdultAgeYears)
	}
	if c.PlayerMaxStartingAgeYears < MinPlayableAdultAgeYears || c.PlayerMaxStartingAgeYears > 80 {
		return fmt.Errorf("%w: character_generation.player_max_starting_age_years must be in [%d, 80]", ErrInvalidArgument, MinPlayableAdultAgeYears)
	}
	if c.PlayerMinStartingAgeYears > c.PlayerMaxStartingAgeYears {
		return fmt.Errorf("%w: character_generation.player_min_starting_age_years must not exceed player_max_starting_age_years", ErrInvalidArgument)
	}
	if c.MaxPlayerGeneratedPerGroup < 1 || c.MaxPlayerGeneratedPerGroup > 5 {
		return fmt.Errorf("%w: character_generation.max_player_generated_per_group must be in [1, 5]", ErrInvalidArgument)
	}
	return nil
}

func (c NPCOwnershipClaimConfig) validate() error {
	if c.MinPlayableAgeYears < MinPlayableAdultAgeYears || c.MinPlayableAgeYears > 80 {
		return fmt.Errorf("%w: npc_ownership_claim.min_playable_age_years must be in [%d, 80]", ErrInvalidArgument, MinPlayableAdultAgeYears)
	}
	if c.MaxPlayableAgeYears < MinPlayableAdultAgeYears || c.MaxPlayableAgeYears > MaxCharacterAgeYears {
		return fmt.Errorf("%w: npc_ownership_claim.max_playable_age_years must be in [%d, %d]", ErrInvalidArgument, MinPlayableAdultAgeYears, MaxCharacterAgeYears)
	}
	if c.MinPlayableAgeYears > c.MaxPlayableAgeYears {
		return fmt.Errorf("%w: npc_ownership_claim.min_playable_age_years must not exceed max_playable_age_years", ErrInvalidArgument)
	}
	if len(c.AllowedCreationSources) == 0 {
		return fmt.Errorf("%w: npc_ownership_claim.allowed_creation_sources must not be empty", ErrInvalidArgument)
	}
	seen := make(map[string]struct{}, len(c.AllowedCreationSources))
	for _, src := range c.AllowedCreationSources {
		switch src {
		case "SYSTEM_SEED", "GM_NPC", "CONCEPTION":
		default:
			return fmt.Errorf("%w: invalid npc_ownership_claim.allowed_creation_sources entry %q", ErrInvalidArgument, src)
		}
		if _, dup := seen[src]; dup {
			return fmt.Errorf("%w: duplicate npc_ownership_claim.allowed_creation_sources entry %q", ErrInvalidArgument, src)
		}
		seen[src] = struct{}{}
	}
	return nil
}

func (c RoleplayEventsConfig) validate() error {
	if c.MaxEventsPerSimMonth < 0 || c.MaxEventsPerSimMonth > 100 {
		return fmt.Errorf("%w: roleplay_events.max_events_per_sim_month must be in [0, 100]", ErrInvalidArgument)
	}
	if c.CooldownSimHours < 0 || c.CooldownSimHours > 720 {
		return fmt.Errorf("%w: roleplay_events.cooldown_sim_hours must be in [0, 720]", ErrInvalidArgument)
	}
	return nil
}

// Clone returns a deep copy of c so callers cannot alias slice fields.
func (c SimulationConfig) Clone() SimulationConfig {
	out := c
	if c.NPCOwnershipClaim.AllowedCreationSources != nil {
		out.NPCOwnershipClaim.AllowedCreationSources = append([]string(nil), c.NPCOwnershipClaim.AllowedCreationSources...)
	}
	return out
}

// MergeAndValidateSimulationConfig applies partial overrides from a JSON/Protobuf
// Struct map onto base, rejects unknown keys, normalizes strings, and enforces
// all [SimulationConfig.Validate] bounds.
func MergeAndValidateSimulationConfig(base SimulationConfig, overrides map[string]any) (SimulationConfig, error) {
	merged := base.Clone()
	if len(overrides) > 0 {
		raw, err := json.Marshal(overrides)
		if err != nil {
			return SimulationConfig{}, fmt.Errorf("%w: invalid simulation_config structure", ErrInvalidArgument)
		}
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&merged); err != nil {
			return SimulationConfig{}, fmt.Errorf("%w: invalid simulation_config override (%w)", ErrInvalidArgument, err)
		}
		var trailing any
		if err := dec.Decode(&trailing); err != io.EOF {
			return SimulationConfig{}, fmt.Errorf("%w: trailing data in simulation_config", ErrInvalidArgument)
		}
	}

	merged.DiscoveryMode = DiscoveryMode(strings.ToUpper(strings.TrimSpace(string(merged.DiscoveryMode))))
	merged.PrenatalLoss.PrenatalCareTier = PrenatalCareTier(strings.ToUpper(strings.TrimSpace(string(merged.PrenatalLoss.PrenatalCareTier))))
	merged.GMPrivateNotes = strings.TrimSpace(merged.GMPrivateNotes)
	if len(merged.NPCOwnershipClaim.AllowedCreationSources) > 0 {
		cleaned := make([]string, len(merged.NPCOwnershipClaim.AllowedCreationSources))
		for i, s := range merged.NPCOwnershipClaim.AllowedCreationSources {
			cleaned[i] = strings.ToUpper(strings.TrimSpace(s))
		}
		merged.NPCOwnershipClaim.AllowedCreationSources = cleaned
	}

	if err := merged.Validate(); err != nil {
		return SimulationConfig{}, err
	}
	return merged, nil
}

// ToMap serializes c into a plain JSON-compatible map suitable for
// google.protobuf.Struct construction.
func (c SimulationConfig) ToMap() (map[string]any, error) {
	raw, err := json.Marshal(c)
	if err != nil {
		return nil, fmt.Errorf("marshal simulation_config: %w", err)
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("unmarshal simulation_config map: %w", err)
	}
	return out, nil
}

// ValidateGroupName trims and validates a campaign Group display name against
// length bounds (3..100 runes), control/HTML safety, and PrincessPink's
// zero-violence and zero-nudity content policy (AGENTS.md §2, ADR-0010).
func ValidateGroupName(raw string) (string, error) {
	if !utf8.ValidString(raw) {
		return "", fmt.Errorf("%w: group name must be valid UTF-8", ErrInvalidArgument)
	}
	trimmed := strings.TrimSpace(raw)
	runeCount := utf8.RuneCountInString(trimmed)
	if runeCount < MinGroupNameLength || runeCount > MaxGroupNameLength {
		return "", fmt.Errorf("%w: group name length must be in [%d, %d] characters", ErrInvalidArgument, MinGroupNameLength, MaxGroupNameLength)
	}
	for _, r := range trimmed {
		if unicode.IsControl(r) {
			return "", fmt.Errorf("%w: group name must not contain control characters", ErrInvalidArgument)
		}
		if r == '<' || r == '>' {
			return "", fmt.Errorf("%w: group name must not contain HTML angle brackets", ErrInvalidArgument)
		}
	}
	for _, tok := range tokenizeAlphanumericLower(trimmed) {
		if _, banned := disallowedDisplayNameTokens[tok]; banned {
			return "", fmt.Errorf("%w: group name violates zero-violence and zero-nudity content policy", ErrInvalidArgument)
		}
	}
	return trimmed, nil
}

// ValidateBoundedSafeText validates an optional bounded text field (such as a
// GM archival note or private campaign note) for valid UTF-8, rune length,
// control-character hygiene, and zero-violence/zero-nudity compliance.
func ValidateBoundedSafeText(field, raw string, maxRunes int, allowNewlines bool) (string, error) {
	if !utf8.ValidString(raw) {
		return "", fmt.Errorf("%w: %s must be valid UTF-8", ErrInvalidArgument, field)
	}
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", nil
	}
	if utf8.RuneCountInString(trimmed) > maxRunes {
		return "", fmt.Errorf("%w: %s exceeds %d characters", ErrInvalidArgument, field, maxRunes)
	}
	for _, r := range trimmed {
		if unicode.IsControl(r) {
			if allowNewlines && (r == '\n' || r == '\r' || r == '\t') {
				continue
			}
			return "", fmt.Errorf("%w: %s must not contain control characters", ErrInvalidArgument, field)
		}
		if r == '<' || r == '>' {
			return "", fmt.Errorf("%w: %s must not contain HTML angle brackets", ErrInvalidArgument, field)
		}
	}
	for _, tok := range tokenizeAlphanumericLower(trimmed) {
		if _, banned := disallowedDisplayNameTokens[tok]; banned {
			return "", fmt.Errorf("%w: %s violates zero-violence and zero-nudity content policy", ErrInvalidArgument, field)
		}
	}
	return trimmed, nil
}

func isFiniteInRange(v, minVal, maxVal float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0) && v >= minVal && v <= maxVal
}
