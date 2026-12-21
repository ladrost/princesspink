// SPDX-License-Identifier: BSD-3-Clause

package domain

import (
	"fmt"
	"math"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/ladrost/princesspink/libs/uuid"
	"github.com/ladrost/princesspink/services/character-registry/internal/refdata"
)

const (
	defaultProjectedGestationDuration = 280 * 24 * time.Hour
	defaultProjectedRecoveryDuration  = 42 * 24 * time.Hour

	// MaxAdjustmentReasonRunes caps GM/Player adjustment rationales stored encrypted.
	MaxAdjustmentReasonRunes = 500
)

var forbiddenPolicyTerms = []string{
	"violence", "violent", "gore", "bloodshed", "weapon", "murder", "kill", "torture", "assault", "rape",
	"nudity", "nude", "explicit", "porn", "pornography", "erotic", "nsfw", "genital", "fetish",
}

var orderedHealthTiers = map[HealthIndicatorCode][]string{
	HealthIndicatorHeart:       {"ILL", "HEALTHY_NOT_SPORTY", "HEALTHY_NORMAL", "HEALTHY_SPORTY"},
	HealthIndicatorMuscle:      {"WEAK", "NORMAL", "SPORTY", "BODY_BUILDER"},
	HealthIndicatorRespiratory: {"IMPAIRED", "BELOW_AVERAGE", "NORMAL", "ATHLETIC"},
	HealthIndicatorMetabolic:   {"IMPAIRED", "BORDERLINE", "NORMAL", "OPTIMAL"},
	HealthIndicatorImmune:      {"COMPROMISED", "BELOW_AVERAGE", "NORMAL", "ROBUST"},
	HealthIndicatorSleep:       {"POOR", "FAIR", "GOOD", "OPTIMAL"},
	HealthIndicatorStress:      {"LOW", "MODERATE", "ELEVATED", "HIGH"},
}

// EligibilityVerdict conveys the structured outcome of era-liveness and NPC
// eligibility checks shared with user-admin.
type EligibilityVerdict struct {
	DenialCode      string
	DenialReason    string
	Eligible        bool
	ReplayImmutable bool
}

// VerifyEraAliveInput bundles point-in-time state required to verify whether a
// Player-owned character may serve as a PC seat inside GroupID at ReferenceSimDate.
type VerifyEraAliveInput struct {
	Identity          CharacterIdentity
	GroupID           uuid.UUID
	OwnerUserID       uuid.UUID
	ReferenceSimDate  SimDate
	ActiveLiveGroupID *uuid.UUID
}

// VerifyEraAliveOwnedCharacter enforces Concept §2.7 and §2.8.4 era-liveness,
// permanent ownership, origin-group exclusion, and single-LIVE_PRIMARY rules.
func VerifyEraAliveOwnedCharacter(in VerifyEraAliveInput) EligibilityVerdict {
	if in.Identity.ID.IsNil() {
		return EligibilityVerdict{DenialCode: "NOT_FOUND", DenialReason: "character not found"}
	}
	if in.Identity.OwnerUserID == nil || *in.Identity.OwnerUserID != in.OwnerUserID {
		return EligibilityVerdict{DenialCode: "NOT_OWNED", DenialReason: "character is not owned by the caller"}
	}
	if in.Identity.CreationSource == CreationSourceConception &&
		in.Identity.OriginGroupID != nil &&
		*in.Identity.OriginGroupID == in.GroupID {
		return EligibilityVerdict{DenialCode: "ORIGIN_GROUP_CHILD_LOCKED", DenialReason: "children born inside a group remain NPCs in their origin group"}
	}
	if in.Identity.DateOfBirth == nil {
		if in.Identity.LifecycleState == LifecycleDeceased {
			return EligibilityVerdict{DenialCode: "PRENATAL_LOSS_UNPLAYABLE", DenialReason: "prenatal loss records are unplayable"}
		}
		return EligibilityVerdict{DenialCode: "NOT_YET_BORN", DenialReason: "unborn characters cannot be selected as PCs"}
	}
	if in.ReferenceSimDate.Before(*in.Identity.DateOfBirth) {
		return EligibilityVerdict{DenialCode: "NOT_YET_ALIVE_AT_REFERENCE_DATE", DenialReason: "character is not yet born on the group simulation date"}
	}
	if in.Identity.DateOfDeath != nil && !in.ReferenceSimDate.Before(*in.Identity.DateOfDeath) {
		return EligibilityVerdict{DenialCode: "DECEASED_AT_REFERENCE_DATE", DenialReason: "character is already deceased on the group simulation date"}
	}

	atSim := in.ReferenceSimDate.ToTimeUTC()
	replayImmutable := isReplayImmutableAt(in.Identity, atSim)
	if !replayImmutable && in.ActiveLiveGroupID != nil && *in.ActiveLiveGroupID != in.GroupID {
		return EligibilityVerdict{DenialCode: "ACTIVE_LIVE_PRIMARY_CONFLICT", DenialReason: "character already holds an active LIVE_PRIMARY participation in another group"}
	}
	return EligibilityVerdict{Eligible: true, ReplayImmutable: replayImmutable}
}

// VerifyUnownedNpcInput bundles point-in-time state required to verify unowned
// NPC activation by a managing GM or atomic takeover via NPC_OWNERSHIP_CLAIM.
type VerifyUnownedNpcInput struct {
	Identity               CharacterIdentity
	GroupID                uuid.UUID
	ReferenceSimDate       SimDate
	ClaimantUserID         *uuid.UUID
	AllowSameGroupGMNPC    bool
	ActiveLiveGroupID      *uuid.UUID
	HasPendingAgreement    bool
	ClaimantHasEraAlivePC  bool
	ClaimantMinPlayableAge int
}

// VerifyUnownedNpcEligible enforces Concept §2.7, §2.8.4, and §2.8.5 unowned NPC
// activation and claim preconditions.
func VerifyUnownedNpcEligible(in VerifyUnownedNpcInput) EligibilityVerdict {
	if in.Identity.ID.IsNil() {
		return EligibilityVerdict{DenialCode: "NOT_FOUND", DenialReason: "character not found"}
	}
	if in.Identity.OwnerUserID != nil {
		return EligibilityVerdict{DenialCode: "CHARACTER_IS_OWNED", DenialReason: "player-owned characters may never be activated as NPCs or claimed"}
	}
	if in.Identity.DateOfBirth == nil {
		if in.Identity.LifecycleState == LifecycleDeceased {
			return EligibilityVerdict{DenialCode: "PRENATAL_LOSS_UNPLAYABLE", DenialReason: "prenatal loss records cannot be activated"}
		}
		return EligibilityVerdict{DenialCode: "NOT_YET_BORN", DenialReason: "unborn records cannot be activated"}
	}
	if in.ReferenceSimDate.Before(*in.Identity.DateOfBirth) {
		return EligibilityVerdict{DenialCode: "NOT_YET_ALIVE_AT_REFERENCE_DATE", DenialReason: "character is not yet born on the group simulation date"}
	}
	if in.Identity.DateOfDeath != nil && !in.ReferenceSimDate.Before(*in.Identity.DateOfDeath) {
		return EligibilityVerdict{DenialCode: "DECEASED_AT_REFERENCE_DATE", DenialReason: "character is already deceased on the group simulation date"}
	}

	atSim := in.ReferenceSimDate.ToTimeUTC()
	replayImmutable := isReplayImmutableAt(in.Identity, atSim)

	if in.ClaimantUserID != nil {
		if in.Identity.CreationSource == CreationSourceConception &&
			in.Identity.OriginGroupID != nil &&
			*in.Identity.OriginGroupID == in.GroupID {
			return EligibilityVerdict{DenialCode: "ORIGIN_GROUP_CHILD_LOCKED", DenialReason: "origin-group children cannot be claimed inside their birth group"}
		}
		if in.Identity.CreationSource == CreationSourceGMNPC &&
			in.Identity.OriginGroupID != nil &&
			*in.Identity.OriginGroupID == in.GroupID &&
			!in.AllowSameGroupGMNPC {
			return EligibilityVerdict{DenialCode: "SAME_GROUP_GM_NPC_FORBIDDEN", DenialReason: "group simulation_config prohibits claiming same-group GM NPCs"}
		}
		if in.HasPendingAgreement {
			return EligibilityVerdict{DenialCode: "PENDING_OWNERSHIP_AGREEMENT", DenialReason: "child has an open parental OWNERSHIP_AGREEMENT"}
		}
		if in.ClaimantHasEraAlivePC {
			return EligibilityVerdict{DenialCode: "CLAIMANT_ALREADY_HAS_ERA_ALIVE_PC", DenialReason: "player already owns an era-alive character for this group era"}
		}
		minAge := max(adultSimulationAgeYears, in.ClaimantMinPlayableAge)
		if in.Identity.DateOfBirth.AgeYearsAt(in.ReferenceSimDate) < minAge {
			return EligibilityVerdict{DenialCode: "PRE_ADULT_NPC_CLAIM_FORBIDDEN", DenialReason: "claimed PC takeover requires adult playable age"}
		}
		if !replayImmutable && in.ActiveLiveGroupID != nil && *in.ActiveLiveGroupID != in.GroupID {
			return EligibilityVerdict{DenialCode: "ACTIVE_LIVE_PRIMARY_CONFLICT", DenialReason: "NPC holds an active LIVE_PRIMARY seat in another group"}
		}
	}

	return EligibilityVerdict{Eligible: true, ReplayImmutable: replayImmutable}
}

// ValidateFemaleWindowInput provides the locked maternal state needed to check
// all six Concept §2.8.3 biological, timeline, and Egg-Reserve gates.
type ValidateFemaleWindowInput struct {
	MotherState             CharacterStateSnapshot
	ReconstructionInput     StateReconstructionInput
	EggReserve              *EggReserveRef
	GroupID                 *uuid.UUID
	CandidateConceptionSim  time.Time
	ProjectedBirthDate      SimDate
	ProjectedRecoveryEndSim time.Time
}

// ValidateFemaleWindowResult carries the structured outcome of all six
// Concept §2.8.3 biological window gates.
type ValidateFemaleWindowResult struct {
	DenialCode                  string
	DenialReason                string
	NextConflictingPregnancySim *time.Time
	AvailableEggCount           int32
	Eligible                    bool
	IsReappearancePregnancy     bool
}

// ValidateFemaleBiologicalWindow enforces all six Concept §2.8.3 gates under
// caller-held FOR UPDATE locking on mother_id:
//  1. Alive at T_sim with projected delivery < date_of_death (recovery capped
//     at date_of_death without mutating date_of_death).
//  2. date_of_first_ovulation <= T_sim < climacterium_date and fertility_score(T_sim) > 0.
//  3. Consistent with canonical unsuperseded MENSTRUATION_CYCLE, immutable
//     CONTRACEPTION_PILL, and monotonic rh_sensitized state at T_sim.
//  4. Zero overlap with any recorded PREGNANCY [started_at_sim, recovery_end_sim].
//  5. Forward-lookahead non-overlap preventing collision with subsequent pregnancies.
//  6. Retained/archived Egg-Reserve DB holds at least one unfertilized oocyte.
func ValidateFemaleBiologicalWindow(in ValidateFemaleWindowInput) ValidateFemaleWindowResult {
	id := in.MotherState.Identity
	// Gate 1 must always evaluate canonical unmasked date_of_death even if
	// MotherState was reconstructed under REALISTIC_FOG.
	if in.ReconstructionInput.Identity.DateOfDeath != nil {
		id.DateOfDeath = in.ReconstructionInput.Identity.DateOfDeath
	}
	if in.ReconstructionInput.Identity.DateOfBirth != nil {
		id.DateOfBirth = in.ReconstructionInput.Identity.DateOfBirth
	}
	candSim := in.CandidateConceptionSim.UTC()
	candDate := SimDateFromTimeUTC(candSim)
	isReapp := isReplayImmutableAt(id, candSim)

	var availEggs int32
	if in.EggReserve != nil {
		availEggs = in.EggReserve.RemainingEggCount
	}

	if id.Gender != GenderFemale {
		return ValidateFemaleWindowResult{
			DenialCode:        "FEMALE_GENDER_REQUIRED",
			DenialReason:      "biological pregnancy window requires a FEMALE character",
			AvailableEggCount: availEggs,
		}
	}

	// Gate 1: Alive at T_sim with projected delivery < date_of_death.
	if id.DateOfBirth == nil || candDate.Before(*id.DateOfBirth) {
		return ValidateFemaleWindowResult{
			DenialCode:              "FEMALE_NOT_ALIVE_AT_SIM",
			DenialReason:            "mother is not yet born at candidate conception timestamp",
			IsReappearancePregnancy: isReapp,
			AvailableEggCount:       availEggs,
		}
	}
	if id.DateOfDeath != nil {
		if !candDate.Before(*id.DateOfDeath) || !in.ProjectedBirthDate.Before(*id.DateOfDeath) {
			return ValidateFemaleWindowResult{
				DenialCode:              "FEMALE_NOT_ALIVE_OR_DELIVERY_AFTER_DEATH",
				DenialReason:            "conception and projected delivery must fall strictly before mother's date_of_death",
				IsReappearancePregnancy: isReapp,
				AvailableEggCount:       availEggs,
			}
		}
	}

	effectiveRecoveryEnd := in.ProjectedRecoveryEndSim.UTC()
	if id.DateOfDeath != nil {
		deathCap := id.DateOfDeath.ToTimeUTC()
		if effectiveRecoveryEnd.After(deathCap) {
			effectiveRecoveryEnd = deathCap
		}
	}

	// Gate 4 & Gate 5 (checked prior to fertility_score because active pregnancy
	// forces fertility_score == 0): non-overlap with prior/ongoing pregnancies
	// and forward lookahead non-overlap.
	for _, p := range in.ReconstructionInput.Pregnancies {
		if !candSim.Before(p.StartedAtSim.UTC()) && candSim.Before(p.RecoveryEndSim.UTC()) {
			t := p.StartedAtSim.UTC()
			return ValidateFemaleWindowResult{
				DenialCode:                  "FEMALE_PREGNANCY_OR_RECOVERY_OVERLAP",
				DenialReason:                "T_sim falls inside an existing pregnancy or postpartum/post-loss recovery window",
				IsReappearancePregnancy:     isReapp,
				AvailableEggCount:           availEggs,
				NextConflictingPregnancySim: &t,
			}
		}
	}
	var earliestForward *time.Time
	for _, p := range in.ReconstructionInput.Pregnancies {
		pStart := p.StartedAtSim.UTC()
		if pStart.After(candSim) && effectiveRecoveryEnd.After(pStart) {
			if earliestForward == nil || pStart.Before(*earliestForward) {
				cp := pStart
				earliestForward = &cp
			}
		}
	}
	if earliestForward != nil {
		return ValidateFemaleWindowResult{
			DenialCode:                  "FEMALE_FORWARD_PREGNANCY_COLLISION",
			DenialReason:                "projected gestation and recovery window collides with a subsequent recorded pregnancy",
			IsReappearancePregnancy:     isReapp,
			AvailableEggCount:           availEggs,
			NextConflictingPregnancySim: earliestForward,
		}
	}

	// Gate 2: Ovulatory window [date_of_first_ovulation, climacterium_date) & fertility_score > 0.
	fr := in.MotherState.FemaleReproduction
	if fr == nil || fr.DateOfFirstOvulation == nil || candDate.Before(*fr.DateOfFirstOvulation) {
		return ValidateFemaleWindowResult{
			DenialCode:              "FEMALE_OUTSIDE_OVULATORY_SPAN_OR_INFERTILE",
			DenialReason:            "mother has not yet reached first ovulation at T_sim",
			IsReappearancePregnancy: isReapp,
			AvailableEggCount:       availEggs,
		}
	}
	if fr.ClimacteriumDate != nil && !candDate.Before(*fr.ClimacteriumDate) {
		return ValidateFemaleWindowResult{
			DenialCode:              "FEMALE_OUTSIDE_OVULATORY_SPAN_OR_INFERTILE",
			DenialReason:            "mother has reached climacterium at T_sim",
			IsReappearancePregnancy: isReapp,
			AvailableEggCount:       availEggs,
		}
	}
	if fr.ClimacteriumState == ClimacteriumClimacteric || in.MotherState.Intercourse == nil || in.MotherState.Intercourse.FertilityScore <= 0 {
		return ValidateFemaleWindowResult{
			DenialCode:              "FEMALE_OUTSIDE_OVULATORY_SPAN_OR_INFERTILE",
			DenialReason:            "mother has zero resolved biological fertility at T_sim",
			IsReappearancePregnancy: isReapp,
			AvailableEggCount:       availEggs,
		}
	}

	// Gate 3: Cycle, immutable CONTRACEPTION_PILL, and monotonic rh_sensitized consistency.
	if hasActiveUnlapsedPill(in.MotherState.MedicalDrugs) {
		code := "FEMALE_ACTIVE_CONTRACEPTION_PILL"
		if isReapp {
			code = "FEMALE_CONTRACEPTION_PILL_IMMUTABLE_BLOCK"
		}
		return ValidateFemaleWindowResult{
			DenialCode:              code,
			DenialReason:            "active unlapsed CONTRACEPTION_PILL blocks biological conception at T_sim",
			IsReappearancePregnancy: isReapp,
			AvailableEggCount:       availEggs,
		}
	}
	for _, c := range in.ReconstructionInput.MenstruationCycles {
		if !candDate.Before(c.StartDate) && !c.EndDate.Before(candDate) {
			if normalizeSafeToken(c.CycleSource) == "PILL_WITHDRAWAL" {
				return ValidateFemaleWindowResult{
					DenialCode:              "FEMALE_CYCLE_INCONSISTENT",
					DenialReason:            "canonical menstruation cycle at T_sim is anovulatory PILL_WITHDRAWAL",
					IsReappearancePregnancy: isReapp,
					AvailableEggCount:       availEggs,
				}
			}
		}
	}

	// Gate 6: Retained/archived Egg-Reserve holds unfertilized oocytes.
	if in.EggReserve == nil || in.EggReserve.RemainingEggCount <= 0 || len(in.EggReserve.ArtifactDEKWrapped) == 0 {
		return ValidateFemaleWindowResult{
			DenialCode:              "FEMALE_EGG_RESERVE_DEPLETED",
			DenialReason:            "retained Egg-Reserve DB holds zero unfertilized oocytes",
			IsReappearancePregnancy: isReapp,
			AvailableEggCount:       0,
		}
	}

	return ValidateFemaleWindowResult{
		Eligible:                true,
		IsReappearancePregnancy: isReapp,
		AvailableEggCount:       availEggs,
	}
}

// ValidateSimulationPairInput packages both canonically locked characters,
// their Group timelines, Egg-Reserve metadata, and scope parameters for
// ValidateSimulationPairAndTimelines (Concept §2.10).
type ValidateSimulationPairInput struct {
	Actor                Actor
	Scope                SimulationScope
	GroupID              *uuid.UUID
	SimulatedAtSim       time.Time
	Protection           EncounterProtection
	IsGMRoleplayEvent    bool
	MaleInput            StateReconstructionInput
	FemaleInput          StateReconstructionInput
	MaleParticipations   []GroupParticipation
	FemaleParticipations []GroupParticipation
	FemaleEggReserve     *EggReserveRef
}

// ValidateSimulationPairResult returns full Concept §2.10 pair, timeline, DP,
// partner affinity, and female biological window verification state.
type ValidateSimulationPairResult struct {
	DenialCode                       string
	DenialReason                     string
	ETAToWillingSim                  *time.Time
	MaleDesire                       *DesireSnapshot
	FemaleDesire                     *DesireSnapshot
	PartnerVisualAffinity            *PartnerVisualAffinity
	Valid                            bool
	FemaleBiologicalWindowEligible   bool
	IsReappearancePregnancyCandidate bool
}

// ValidateSimulationPairAndTimelines enforces Concept §2.10 Rules 1–4,
// ADR-0020 Desire Points willingness & zero-erection lock, ADR-0021 dual-age
// partner visual affinity, and Concept §2.8.3 6-gate female window verification.
func ValidateSimulationPairAndTimelines(
	in ValidateSimulationPairInput,
	ds *refdata.LoadedDatasets,
) ValidateSimulationPairResult {
	simAt := in.SimulatedAtSim.UTC()
	simDate := SimDateFromTimeUTC(simAt)
	maleID := in.MaleInput.Identity.ID
	femaleID := in.FemaleInput.Identity.ID

	if maleID == femaleID {
		return ValidateSimulationPairResult{
			DenialCode:   "IDENTICAL_PAIR_CHARACTERS_FORBIDDEN",
			DenialReason: "male_character_id and female_character_id must be two distinct characters",
		}
	}
	if in.MaleInput.Identity.Gender != GenderMale || in.FemaleInput.Identity.Gender != GenderFemale {
		return ValidateSimulationPairResult{
			DenialCode:   "PAIR_GENDER_MISMATCH",
			DenialReason: "reproduction simulation requires strictly 1 MALE and 1 FEMALE character",
		}
	}

	switch in.Scope {
	case SimulationScopeGroup:
		if in.GroupID == nil || in.GroupID.IsNil() {
			return ValidateSimulationPairResult{DenialCode: "GROUP_ID_REQUIRED", DenialReason: "group_id is required for GROUP scope"}
		}
		if !hasActiveParticipationInGroup(in.MaleParticipations, *in.GroupID, simAt) ||
			!hasActiveParticipationInGroup(in.FemaleParticipations, *in.GroupID, simAt) {
			return ValidateSimulationPairResult{
				DenialCode:   "PARTICIPANT_NOT_ACTIVE_IN_GROUP",
				DenialReason: "both characters must hold ACTIVE participation in the target Group at T_sim",
			}
		}

	case SimulationScopePlayerStandalone:
		if in.MaleInput.Identity.OwnerUserID == nil || *in.MaleInput.Identity.OwnerUserID != in.Actor.UserID ||
			in.FemaleInput.Identity.OwnerUserID == nil || *in.FemaleInput.Identity.OwnerUserID != in.Actor.UserID {
			return ValidateSimulationPairResult{
				DenialCode:   "PLAYER_STANDALONE_REQUIRES_MUTUAL_OWNERSHIP",
				DenialReason: "player standalone simulation requires the caller to own both the male and female characters",
			}
		}
		if hasAnyActiveParticipation(in.MaleParticipations) || hasAnyActiveParticipation(in.FemaleParticipations) {
			return ValidateSimulationPairResult{
				DenialCode:   "ACTIVE_GROUP_PARTICIPATION_FORBIDDEN",
				DenialReason: "neither character may belong to any non-archived Group during PLAYER_STANDALONE simulation",
			}
		}
		projectedEnd := simAt.Add(defaultProjectedGestationDuration + defaultProjectedRecoveryDuration)
		if overlapsAnyGroupTimeline(in.MaleParticipations, simAt, simAt) ||
			overlapsAnyGroupTimeline(in.FemaleParticipations, simAt, projectedEnd) {
			return ValidateSimulationPairResult{
				DenialCode:   "TIMELINE_OVERLAP_FORBIDDEN",
				DenialReason: "PLAYER_STANDALONE simulation date and projected maternal recovery must fall strictly outside all Group membership timelines",
			}
		}

	default:
		return ValidateSimulationPairResult{DenialCode: "INVALID_SIMULATION_SCOPE", DenialReason: "unsupported simulation scope"}
	}

	maleInput := in.MaleInput
	maleInput.AtSim = simAt
	maleInput.GroupID = in.GroupID
	maleInput.DiscoveryMode = DiscoveryModeClinicalTransparent

	femaleInput := in.FemaleInput
	femaleInput.AtSim = simAt
	femaleInput.GroupID = in.GroupID
	femaleInput.DiscoveryMode = DiscoveryModeClinicalTransparent

	maleSnap, err := ReconstructStateAtSimTick(maleInput)
	if err != nil {
		return ValidateSimulationPairResult{
			DenialCode:   "CHARACTER_NOT_ALIVE_AT_SIM",
			DenialReason: "male character is not alive at simulated_at_sim",
		}
	}
	femaleSnap, err := ReconstructStateAtSimTick(femaleInput)
	if err != nil {
		return ValidateSimulationPairResult{
			DenialCode:   "CHARACTER_NOT_ALIVE_AT_SIM",
			DenialReason: "female character is not alive at simulated_at_sim",
		}
	}

	if !isAliveAt(maleSnap.Identity, simDate) || !isAliveAt(femaleSnap.Identity, simDate) {
		return ValidateSimulationPairResult{
			DenialCode:   "CHARACTER_NOT_ALIVE_AT_SIM",
			DenialReason: "both characters must be simultaneously ALIVE at simulated_at_sim",
		}
	}

	if maleSnap.Identity.DateOfBirth.AgeYearsAt(simDate) < adultSimulationAgeYears ||
		femaleSnap.Identity.DateOfBirth.AgeYearsAt(simDate) < adultSimulationAgeYears {
		return ValidateSimulationPairResult{
			DenialCode:   "PRE_ADULT_BLOCKED",
			DenialReason: "both characters must be adults (>= 18 simulated years) at simulated_at_sim",
		}
	}

	maleDesireRes, err := EvaluateDesireState(maleSnap, maleInput, &femaleSnap, ds)
	if err != nil {
		return ValidateSimulationPairResult{
			DenialCode:   "DESIRE_EVALUATION_FAILED",
			DenialReason: err.Error(),
		}
	}
	femaleDesireRes, err := EvaluateDesireState(femaleSnap, femaleInput, &maleSnap, ds)
	if err != nil {
		return ValidateSimulationPairResult{
			DenialCode:   "DESIRE_EVALUATION_FAILED",
			DenialReason: err.Error(),
		}
	}

	projBirth := SimDateFromTimeUTC(simAt.Add(defaultProjectedGestationDuration))
	projRecovery := simAt.Add(defaultProjectedGestationDuration + defaultProjectedRecoveryDuration)
	winRes := ValidateFemaleBiologicalWindow(ValidateFemaleWindowInput{
		MotherState:             femaleSnap,
		ReconstructionInput:     femaleInput,
		EggReserve:              in.FemaleEggReserve,
		GroupID:                 in.GroupID,
		CandidateConceptionSim:  simAt,
		ProjectedBirthDate:      projBirth,
		ProjectedRecoveryEndSim: projRecovery,
	})

	baseResult := ValidateSimulationPairResult{
		MaleDesire:                       &maleDesireRes.Snapshot,
		FemaleDesire:                     &femaleDesireRes.Snapshot,
		PartnerVisualAffinity:            maleDesireRes.PartnerAffinity,
		FemaleBiologicalWindowEligible:   winRes.Eligible,
		IsReappearancePregnancyCandidate: winRes.IsReappearancePregnancy,
	}

	if in.Scope == SimulationScopePlayerStandalone &&
		(winRes.DenialCode == "FEMALE_PREGNANCY_OR_RECOVERY_OVERLAP" || winRes.DenialCode == "FEMALE_FORWARD_PREGNANCY_COLLISION") {
		baseResult.DenialCode = "TIMELINE_OVERLAP_FORBIDDEN"
		baseResult.DenialReason = "PLAYER_STANDALONE projected maternal pregnancy and recovery overlaps a recorded pregnancy window"
		return baseResult
	}

	if maleSnap.MaleReproduction == nil || maleSnap.MaleReproduction.DateOfFirstFertility == nil ||
		simDate.Before(*maleSnap.MaleReproduction.DateOfFirstFertility) ||
		maleSnap.Intercourse == nil || maleSnap.Intercourse.FertilityScore <= 0 {
		baseResult.DenialCode = "MALE_INFERTILE_AT_SIM"
		baseResult.DenialReason = "male character is not biologically fertile at simulated_at_sim"
		return baseResult
	}
	if femaleSnap.FemaleReproduction == nil || femaleSnap.FemaleReproduction.DateOfFirstOvulation == nil ||
		simDate.Before(*femaleSnap.FemaleReproduction.DateOfFirstOvulation) ||
		(femaleSnap.FemaleReproduction.ClimacteriumDate != nil && !simDate.Before(*femaleSnap.FemaleReproduction.ClimacteriumDate)) ||
		femaleSnap.Intercourse == nil || femaleSnap.Intercourse.FertilityScore <= 0 {
		baseResult.DenialCode = "FEMALE_INFERTILE_AT_SIM"
		baseResult.DenialReason = "female character is not biologically fertile at simulated_at_sim"
		return baseResult
	}

	if maleDesireRes.Snapshot.DesireState == DesireStateRefractorySatisfied ||
		maleDesireRes.Snapshot.DesireState == DesireStateRefractoryLocked {
		baseResult.DenialCode = "MALE_REFRACTORY_LOCKOUT"
		baseResult.DenialReason = "male character is inside post-ejaculatory absolute refractory lockout"
		baseResult.ETAToWillingSim = maleDesireRes.ETAToWillingSim
		return baseResult
	}
	if maleDesireRes.Snapshot.CurrentDP <= 0 {
		baseResult.DenialCode = "MALE_NO_ERECTION_ZERO_DESIRE"
		baseResult.DenialReason = "male character has 0 Desire Points (SATISFIED, zero erection even with VIAGRA)"
		baseResult.ETAToWillingSim = maleDesireRes.ETAToWillingSim
		return baseResult
	}
	if maleDesireRes.PartnerAffinity != nil && maleDesireRes.PartnerAffinity.MaleUnwillingLowAttraction {
		baseResult.DenialCode = "MALE_UNWILLING_LOW_PARTNER_ATTRACTION"
		baseResult.DenialReason = "male pair encounter Desire Points dropped to 0 due to low visual preference alignment"
		baseResult.ETAToWillingSim = maleDesireRes.ETAToWillingSim
		return baseResult
	}
	if femaleDesireRes.Snapshot.CurrentDP <= 0 || !femaleDesireRes.Snapshot.WillingToStartIntercourse {
		baseResult.DenialCode = "CHARACTER_SATISFIED_ZERO_DESIRE"
		baseResult.DenialReason = "female character has 0 Desire Points (SATISFIED, unwilling to start intercourse)"
		baseResult.ETAToWillingSim = femaleDesireRes.ETAToWillingSim
		return baseResult
	}
	if !maleDesireRes.Snapshot.ErectionAchievable || maleDesireRes.Snapshot.EffectiveErectionQuality <= 0 {
		baseResult.DenialCode = "MALE_ERECTION_UNAVAILABLE"
		baseResult.DenialReason = "male effective erection quality is 0 at simulated_at_sim"
		baseResult.ETAToWillingSim = maleDesireRes.ETAToWillingSim
		return baseResult
	}

	baseResult.Valid = true
	return baseResult
}

// ValidateSafeRationale validates bounded non-empty text enforcing zero-violence
// and zero-nudity safety policies (Concept §1.4, AGENTS §2).
func ValidateSafeRationale(field, raw string, maxRunes int, required bool) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		if required {
			return "", fmt.Errorf("%w: %s is required", ErrInvalidArgument, field)
		}
		return "", nil
	}
	if utf8.RuneCountInString(trimmed) > maxRunes {
		return "", fmt.Errorf("%w: %s exceeds %d characters", ErrInvalidArgument, field, maxRunes)
	}
	for _, r := range trimmed {
		if unicode.IsControl(r) && r != '\n' && r != '\t' {
			return "", fmt.Errorf("%w: %s contains invalid control characters", ErrInvalidArgument, field)
		}
	}
	lower := strings.ToLower(trimmed)
	for _, term := range forbiddenPolicyTerms {
		if containsWordToken(lower, term) {
			return "", fmt.Errorf("%w: %s violates zero-violence/zero-nudity content policy", ErrPolicyViolation, field)
		}
	}
	return trimmed, nil
}

// ValidateWeightAdjustmentBounds validates GM LIVE_PRIMARY weight adjustments
// against GROUP.simulation_config BMI, delta kg, and delta percentage bounds.
func ValidateWeightAdjustmentBounds(
	heightCM *float32,
	prevWeightKG float32,
	newWeightKG float32,
	cfg WeightAdjustmentConfig,
) error {
	if !cfg.Enabled {
		return fmt.Errorf("%w: GM weight adjustments are disabled in group simulation_config", ErrFailedPrecondition)
	}
	w := float64(newWeightKG)
	if math.IsNaN(w) || math.IsInf(w, 0) || w <= 0 || w > 350.0 {
		return fmt.Errorf("%w: new_weight_kg must be in (0, 350] kg", ErrInvalidArgument)
	}
	prev := float64(prevWeightKG)
	if prev > 0 {
		delta := math.Abs(w - prev)
		if cfg.MaxDeltaKg > 0 && delta > cfg.MaxDeltaKg+1e-6 {
			return fmt.Errorf("%w: weight delta %.2f kg exceeds max_delta_kg %.2f", ErrFailedPrecondition, delta, cfg.MaxDeltaKg)
		}
		if cfg.MaxDeltaPct > 0 {
			pct := (delta / prev) * 100.0
			if pct > cfg.MaxDeltaPct+1e-6 {
				return fmt.Errorf("%w: weight delta %.2f%% exceeds max_delta_pct %.2f%%", ErrFailedPrecondition, pct, cfg.MaxDeltaPct)
			}
		}
	}
	if heightCM != nil && *heightCM > 0 {
		hm := float64(*heightCM) / 100.0
		bmi := w / (hm * hm)
		if (cfg.MinBMI > 0 && bmi < cfg.MinBMI) || (cfg.MaxBMI > 0 && bmi > cfg.MaxBMI) {
			return fmt.Errorf("%w: resulting BMI %.2f falls outside configured [%.1f, %.1f]", ErrFailedPrecondition, bmi, cfg.MinBMI, cfg.MaxBMI)
		}
	}
	return nil
}

// ValidateHealthAdjustmentValue validates indicator target values and enforces
// GROUP.simulation_config tier shift limits and female-only vaginismus guards.
func ValidateHealthAdjustmentValue(
	code HealthIndicatorCode,
	gender Gender,
	current *HealthProfile,
	femaleRepro *FemaleReproductiveProfile,
	newValue string,
	maxTierShift int,
) (prevVal string, normalizedNew string, attrDomain AttributeDomain, err error) {
	if !code.Valid() {
		return "", "", "", fmt.Errorf("%w: unsupported health indicator_code %q", ErrInvalidArgument, code)
	}
	valNorm := strings.TrimSpace(newValue)
	if valNorm == "" {
		return "", "", "", fmt.Errorf("%w: new_value is required", ErrInvalidArgument)
	}

	if code == HealthIndicatorVaginismus {
		if gender != GenderFemale {
			return "", "", "", fmt.Errorf("%w: VAGINISMUS applies strictly to FEMALE characters", ErrFailedPrecondition)
		}
		lower := strings.ToLower(valNorm)
		if lower != "true" && lower != "false" {
			return "", "", "", fmt.Errorf("%w: VAGINISMUS new_value must be \"true\" or \"false\"", ErrInvalidArgument)
		}
		prev := "false"
		if femaleRepro != nil && femaleRepro.Vaginismus {
			prev = "true"
		}
		if prev == lower {
			return "", "", "", fmt.Errorf("%w: VAGINISMUS already equals %s", ErrInvalidArgument, lower)
		}
		return prev, lower, AttributeDomainReproduction, nil
	}

	tiers, ok := orderedHealthTiers[code]
	if !ok {
		return "", "", "", fmt.Errorf("%w: missing tier order for %q", ErrInvalidArgument, code)
	}
	upperNew := strings.ToUpper(valNorm)
	newIdx := indexOfString(tiers, upperNew)
	if newIdx < 0 {
		return "", "", "", fmt.Errorf("%w: invalid tier %q for %s", ErrInvalidArgument, newValue, code)
	}

	prev := currentHealthTier(current, code)
	if prev == upperNew {
		return "", "", "", fmt.Errorf("%w: %s already equals %s", ErrInvalidArgument, code, upperNew)
	}
	if maxTierShift > 0 {
		oldIdx := indexOfString(tiers, prev)
		if oldIdx >= 0 {
			diff := newIdx - oldIdx
			if diff < 0 {
				diff = -diff
			}
			if diff > maxTierShift {
				return "", "", "", fmt.Errorf("%w: tier shift %d exceeds max_tier_shift_per_adjustment %d", ErrFailedPrecondition, diff, maxTierShift)
			}
		}
	}
	return prev, upperNew, AttributeDomainHealth, nil
}

func currentHealthTier(h *HealthProfile, code HealthIndicatorCode) string {
	if h == nil {
		return ""
	}
	switch code {
	case HealthIndicatorHeart:
		return h.HeartHealth
	case HealthIndicatorMuscle:
		return h.MuscleCondition
	case HealthIndicatorRespiratory:
		return h.RespiratoryHealth
	case HealthIndicatorMetabolic:
		return h.MetabolicHealth
	case HealthIndicatorImmune:
		return h.ImmuneHealth
	case HealthIndicatorSleep:
		return h.SleepRecoveryQuality
	case HealthIndicatorStress:
		return h.StressLevel
	default:
		return ""
	}
}

func isReplayImmutableAt(id CharacterIdentity, atSim time.Time) bool {
	if id.LifeSimulationStatus == LifeSimulationStatusCompleted {
		return true
	}
	return id.SimulatedUntilSim != nil && !atSim.UTC().After(id.SimulatedUntilSim.UTC())
}

func isAliveAt(id CharacterIdentity, atDate SimDate) bool {
	if id.DateOfBirth == nil || atDate.Before(*id.DateOfBirth) {
		return false
	}
	if id.DateOfDeath != nil && !atDate.Before(*id.DateOfDeath) {
		return false
	}
	return true
}

func hasActiveParticipationInGroup(parts []GroupParticipation, groupID uuid.UUID, atSim time.Time) bool {
	for _, p := range parts {
		if p.GroupID == groupID && p.Status == ParticipationStatusActive && !p.EntrySimDate.UTC().After(atSim) {
			return true
		}
	}
	return false
}

func hasAnyActiveParticipation(parts []GroupParticipation) bool {
	for _, p := range parts {
		if p.Status == ParticipationStatusActive {
			return true
		}
	}
	return false
}

func overlapsAnyGroupTimeline(parts []GroupParticipation, startSim, endSim time.Time) bool {
	for _, p := range parts {
		pStart := p.EntrySimDate.UTC()
		if p.ExitSimDate == nil {
			if !endSim.Before(pStart) {
				return true
			}
			continue
		}
		pEnd := p.ExitSimDate.UTC()
		if !endSim.Before(pStart) && !startSim.After(pEnd) {
			return true
		}
	}
	return false
}

func indexOfString(slice []string, target string) int {
	for i, v := range slice {
		if v == target {
			return i
		}
	}
	return -1
}

func containsWordToken(haystack, word string) bool {
	for start := 0; start < len(haystack); {
		idx := strings.Index(haystack[start:], word)
		if idx < 0 {
			return false
		}
		pos := start + idx
		leftOK := pos == 0 || !unicode.IsLetter(rune(haystack[pos-1]))
		rightPos := pos + len(word)
		rightOK := rightPos >= len(haystack) || !unicode.IsLetter(rune(haystack[rightPos]))
		if leftOK && rightOK {
			return true
		}
		start = pos + len(word)
	}
	return false
}
