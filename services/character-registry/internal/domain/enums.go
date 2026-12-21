// SPDX-License-Identifier: BSD-3-Clause

package domain

// Role enumerates platform authorization roles evaluated on incoming actor claims.
type Role string

const (
	// RolePlayer represents a standard RPG player owning characters.
	RolePlayer Role = "PLAYER"
	// RoleGameMaster represents a campaign Game Master.
	RoleGameMaster Role = "GAME_MASTER"
	// RoleSystemAdmin represents an exclusive platform system administrator.
	RoleSystemAdmin Role = "SYSTEM_ADMIN"
	// RoleScientist represents a read-only biology researcher.
	RoleScientist Role = "SCIENTIST"
)

// Gender represents immutable biological sex assigned at conception or generation.
type Gender string

const (
	// GenderFemale represents XX biological female sex.
	GenderFemale Gender = "FEMALE"
	// GenderMale represents XY biological male sex.
	GenderMale Gender = "MALE"
)

// Valid reports whether g is a recognized biological sex.
func (g Gender) Valid() bool {
	return g == GenderFemale || g == GenderMale
}

// BloodType enumerates the 8 Mendelian ABO + RhD blood phenotypes.
type BloodType string

const (
	// BloodTypeAPos represents A+.
	BloodTypeAPos BloodType = "A+"
	// BloodTypeANeg represents A-.
	BloodTypeANeg BloodType = "A-"
	// BloodTypeBPos represents B+.
	BloodTypeBPos BloodType = "B+"
	// BloodTypeBNeg represents B-.
	BloodTypeBNeg BloodType = "B-"
	// BloodTypeABPos represents AB+.
	BloodTypeABPos BloodType = "AB+"
	// BloodTypeABNeg represents AB-.
	BloodTypeABNeg BloodType = "AB-"
	// BloodTypeOPos represents O+.
	BloodTypeOPos BloodType = "O+"
	// BloodTypeONeg represents O-.
	BloodTypeONeg BloodType = "O-"
)

// Valid reports whether b is one of the 8 valid ABO + RhD blood types.
func (b BloodType) Valid() bool {
	switch b {
	case BloodTypeAPos, BloodTypeANeg, BloodTypeBPos, BloodTypeBNeg,
		BloodTypeABPos, BloodTypeABNeg, BloodTypeOPos, BloodTypeONeg:
		return true
	default:
		return false
	}
}

// CreationSource records how a character entered the PrincessPink universe.
type CreationSource string

const (
	// CreationSourceConception indicates a character conceived by two biological parents.
	CreationSourceConception CreationSource = "CONCEPTION"
	// CreationSourceSystemSeed indicates a Stage 6 bootstrap founder NPC.
	CreationSourceSystemSeed CreationSource = "SYSTEM_SEED"
	// CreationSourceGMNPC indicates a bounded parentless GM NPC.
	CreationSourceGMNPC CreationSource = "GM_NPC"
	// CreationSourcePlayerNewFamily indicates a Player-generated new family founder.
	CreationSourcePlayerNewFamily CreationSource = "PLAYER_NEW_FAMILY"
	// CreationSourcePlayerGroupJoin indicates a Player-generated Group-join founder.
	CreationSourcePlayerGroupJoin CreationSource = "PLAYER_GROUP_JOIN"
)

// Valid reports whether s is a supported creation source.
func (s CreationSource) Valid() bool {
	switch s {
	case CreationSourceConception, CreationSourceSystemSeed, CreationSourceGMNPC,
		CreationSourcePlayerNewFamily, CreationSourcePlayerGroupJoin:
		return true
	default:
		return false
	}
}

// LifecycleState represents a character's biological lifecycle stage.
type LifecycleState string

const (
	// LifecycleConceived represents a pre-implantation / early conception.
	LifecycleConceived LifecycleState = "CONCEIVED"
	// LifecycleGestating represents a clinically recognized ongoing gestation.
	LifecycleGestating LifecycleState = "GESTATING"
	// LifecycleAlive represents a live-born or generated living character.
	LifecycleAlive LifecycleState = "ALIVE"
	// LifecycleDeceased represents natural mortality or natural prenatal loss.
	LifecycleDeceased LifecycleState = "DECEASED"
)

// Valid reports whether s is a valid lifecycle state.
func (s LifecycleState) Valid() bool {
	switch s {
	case LifecycleConceived, LifecycleGestating, LifecycleAlive, LifecycleDeceased:
		return true
	default:
		return false
	}
}

// LifeSimulationStatus distinguishes actively advancing lives from completed ones.
type LifeSimulationStatus string

const (
	// LifeSimulationStatusLiveSimulating indicates canonical history may still advance.
	LifeSimulationStatusLiveSimulating LifeSimulationStatus = "LIVE_SIMULATING"
	// LifeSimulationStatusCompleted indicates canonical non-pregnancy history is sealed REPLAY_IMMUTABLE.
	LifeSimulationStatusCompleted LifeSimulationStatus = "COMPLETED"
)

// Valid reports whether s is a recognized life simulation status.
func (s LifeSimulationStatus) Valid() bool {
	return s == LifeSimulationStatusLiveSimulating || s == LifeSimulationStatusCompleted
}

// SimulationMode defines how a character participates in a Group context.
type SimulationMode string

const (
	// SimulationModeLivePrimary indicates the sole Group advancing simulated_until_sim.
	SimulationModeLivePrimary SimulationMode = "LIVE_PRIMARY"
	// SimulationModeReplayImmutable indicates point-in-time replay (with scoped §2.8.3 pregnancy writes only).
	SimulationModeReplayImmutable SimulationMode = "REPLAY_IMMUTABLE"
)

// DiscoveryMode governs whether subclinical and concealed clinical state is masked.
type DiscoveryMode string

const (
	// DiscoveryModeRealisticFog conceals unconfirmed conceptions, pre-implantation losses, and cancer PRS.
	DiscoveryModeRealisticFog DiscoveryMode = "REALISTIC_FOG"
	// DiscoveryModeClinicalTransparent reveals full clinical biology.
	DiscoveryModeClinicalTransparent DiscoveryMode = "CLINICAL_TRANSPARENT"
)

// NaturalCauseCategory records strictly non-graphic natural causes of death.
type NaturalCauseCategory string

const (
	// NaturalCauseBreastNeoplasm indicates competing-risk breast-cancer mortality (ADR-0021).
	NaturalCauseBreastNeoplasm NaturalCauseCategory = "BREAST_NEOPLASM_NATURAL"
	// NaturalCauseCardiovascular indicates natural cardiovascular mortality.
	NaturalCauseCardiovascular NaturalCauseCategory = "CARDIOVASCULAR_NATURAL"
	// NaturalCauseSenescence indicates advanced-age biological senescence.
	NaturalCauseSenescence NaturalCauseCategory = "SENESCENCE_NATURAL"
	// NaturalCauseMetabolic indicates natural endocrine/metabolic mortality.
	NaturalCauseMetabolic NaturalCauseCategory = "METABOLIC_NATURAL"
	// NaturalCauseRespiratory indicates natural respiratory mortality.
	NaturalCauseRespiratory NaturalCauseCategory = "RESPIRATORY_NATURAL"
	// NaturalCauseInfectious indicates natural infectious mortality.
	NaturalCauseInfectious NaturalCauseCategory = "INFECTIOUS_NATURAL"
	// NaturalCauseOther indicates other natural actuarial mortality.
	NaturalCauseOther NaturalCauseCategory = "OTHER_NATURAL"
	// NaturalCausePrenatalLoss indicates natural prenatal loss prior to birth.
	NaturalCausePrenatalLoss NaturalCauseCategory = "PRENATAL_LOSS"
)

// AttributeDomain classifies ledger rows in character_registry.character_attribute_history.
type AttributeDomain string

const (
	// AttributeDomainAppearance covers eye, hair, skin, and breast appearance attributes.
	AttributeDomainAppearance AttributeDomain = "APPEARANCE"
	// AttributeDomainAnthropometric covers height_cm and weight_kg.
	AttributeDomainAnthropometric AttributeDomain = "ANTHROPOMETRIC"
	// AttributeDomainHealth covers health profile, mastalgia comfort, and gestational shifts.
	AttributeDomainHealth AttributeDomain = "HEALTH"
	// AttributeDomainIntercourse covers fertility, libido, stamina, and Desire Points checkpoints.
	AttributeDomainIntercourse AttributeDomain = "INTERCOURSE"
	// AttributeDomainMedication covers systemic drug toggles and pill lapses.
	AttributeDomainMedication AttributeDomain = "MEDICATION"
	// AttributeDomainReproduction covers menarche, ovulation, climacterium, and rh_sensitized transitions.
	AttributeDomainReproduction AttributeDomain = "REPRODUCTION"
	// AttributeDomainLifecycle covers conception, birth, mortality, and life seal transitions.
	AttributeDomainLifecycle AttributeDomain = "LIFECYCLE"
)

// Valid reports whether d is a permitted character_attribute_history domain.
func (d AttributeDomain) Valid() bool {
	switch d {
	case AttributeDomainAppearance, AttributeDomainAnthropometric, AttributeDomainHealth,
		AttributeDomainIntercourse, AttributeDomainMedication, AttributeDomainReproduction, AttributeDomainLifecycle:
		return true
	default:
		return false
	}
}

// HistoryChangeSource identifies the authoritative origin of a ledger entry.
type HistoryChangeSource string

const (
	// HistorySourceSimTick indicates regular LIVE_PRIMARY simulation progression.
	HistorySourceSimTick HistoryChangeSource = "SIM_TICK"
	// HistorySourceSimGeneration indicates initial parentless founder generation.
	HistorySourceSimGeneration HistoryChangeSource = "SIM_GENERATION"
	// HistorySourceRPLifestyle indicates Player lifestyle or training changes.
	HistorySourceRPLifestyle HistoryChangeSource = "RP_LIFESTYLE"
	// HistorySourceRPMedication indicates Player gender-filtered drug toggles.
	HistorySourceRPMedication HistoryChangeSource = "RP_MEDICATION"
	// HistorySourceRPEvent indicates GM role-play element changes.
	HistorySourceRPEvent HistoryChangeSource = "RP_EVENT"
	// HistorySourceGMAdjustment indicates audited GM weight or health adjustments.
	HistorySourceGMAdjustment HistoryChangeSource = "GM_ADJUSTMENT"
	// HistorySourceGestation indicates LIVE_PRIMARY gestation shifts.
	HistorySourceGestation HistoryChangeSource = "GESTATION"
	// HistorySourcePrenatalLoss indicates LIVE_PRIMARY post-loss maternal recovery shifts.
	HistorySourcePrenatalLoss HistoryChangeSource = "PRENATAL_LOSS"
	// HistorySourceReappearanceGestation indicates §2.8.3 allow-listed reappearance pregnancy updates.
	HistorySourceReappearanceGestation HistoryChangeSource = "REAPPEARANCE_GESTATION"
	// HistorySourceReappearancePrenatalLoss indicates §2.8.3 allow-listed reappearance post-loss updates.
	HistorySourceReappearancePrenatalLoss HistoryChangeSource = "REAPPEARANCE_PRENATAL_LOSS"
	// HistorySourceLifecycle indicates birth, menarche, climacterium, or mortality lifecycle transitions.
	HistorySourceLifecycle HistoryChangeSource = "LIFECYCLE"
)

// Valid reports whether s is a valid history change source.
func (s HistoryChangeSource) Valid() bool {
	switch s {
	case HistorySourceSimTick, HistorySourceSimGeneration, HistorySourceRPLifestyle,
		HistorySourceRPMedication, HistorySourceRPEvent, HistorySourceGMAdjustment,
		HistorySourceGestation, HistorySourcePrenatalLoss, HistorySourceReappearanceGestation,
		HistorySourceReappearancePrenatalLoss, HistorySourceLifecycle:
		return true
	default:
		return false
	}
}

// IsManualEdit reports whether s represents a Player/GM manual edit blocked on
// T_sim <= simulated_until_sim under Concept §2.8.1.
func (s HistoryChangeSource) IsManualEdit() bool {
	switch s {
	case HistorySourceRPLifestyle, HistorySourceRPMedication, HistorySourceGMAdjustment:
		return true
	default:
		return false
	}
}

// IsReappearancePregnancySource reports whether s is scoped strictly to §2.8.3
// reappearance pregnancies.
func (s HistoryChangeSource) IsReappearancePregnancySource() bool {
	return s == HistorySourceReappearanceGestation || s == HistorySourceReappearancePrenatalLoss
}

// ClimacteriumState classifies female ovarian lifecycle milestones.
type ClimacteriumState string

const (
	// ClimacteriumPreMenarche indicates childhood prior to first menstruation.
	ClimacteriumPreMenarche ClimacteriumState = "PRE_MENARCHE"
	// ClimacteriumReproductive indicates active ovulatory reproductive years.
	ClimacteriumReproductive ClimacteriumState = "REPRODUCTIVE"
	// ClimacteriumPerimenopausal indicates declining follicular reserve approaching menopause.
	ClimacteriumPerimenopausal ClimacteriumState = "PERIMENOPAUSAL"
	// ClimacteriumClimacteric indicates permanent post-menopausal anovulatory baseline.
	ClimacteriumClimacteric ClimacteriumState = "CLIMACTERIC"
)

// OvarianCyclePhase classifies the current phase of a female character's ovarian/obstetric timeline.
type OvarianCyclePhase string

const (
	// OvarianPhasePreMenarche indicates pre-pubertal state.
	OvarianPhasePreMenarche OvarianCyclePhase = "PRE_MENARCHE"
	// OvarianPhaseMenstrual indicates menstrual shedding.
	OvarianPhaseMenstrual OvarianCyclePhase = "MENSTRUAL"
	// OvarianPhaseFollicular indicates follicular maturation.
	OvarianPhaseFollicular OvarianCyclePhase = "FOLLICULAR"
	// OvarianPhaseOvulation indicates periovulatory peak fertility window.
	OvarianPhaseOvulation OvarianCyclePhase = "OVULATION"
	// OvarianPhaseLuteal indicates post-ovulatory luteal phase.
	OvarianPhaseLuteal OvarianCyclePhase = "LUTEAL"
	// OvarianPhasePregnant indicates active gestation (fertility_score = 0).
	OvarianPhasePregnant OvarianCyclePhase = "PREGNANT"
	// OvarianPhasePostpartumRecovery indicates postpartum recovery prior to recovery_end_sim.
	OvarianPhasePostpartumRecovery OvarianCyclePhase = "POSTPARTUM_RECOVERY"
	// OvarianPhasePostLossRecovery indicates post-prenatal-loss recovery prior to recovery_end_sim.
	OvarianPhasePostLossRecovery OvarianCyclePhase = "POST_LOSS_RECOVERY"
	// OvarianPhasePerimenopausal indicates irregular perimenopausal cycling.
	OvarianPhasePerimenopausal OvarianCyclePhase = "PERIMENOPAUSAL"
	// OvarianPhaseClimacteric indicates permanent climacteric state.
	OvarianPhaseClimacteric OvarianCyclePhase = "CLIMACTERIC"
)

// BreastSizeBand enumerates clinical female breast size bands (ADR-0021).
type BreastSizeBand string

const (
	// BreastSizePrePubertal indicates pre-thelarche child-safety lock (0 mL).
	BreastSizePrePubertal BreastSizeBand = "PRE_PUBERTAL"
	// BreastSizeDeveloping indicates adolescent Tanner II-V maturation (< 18).
	BreastSizeDeveloping BreastSizeBand = "DEVELOPING"
	// BreastSizeVerySmall indicates adult clinical band AA.
	BreastSizeVerySmall BreastSizeBand = "VERY_SMALL"
	// BreastSizeSmall indicates adult clinical band A.
	BreastSizeSmall BreastSizeBand = "SMALL"
	// BreastSizeSmallMedium indicates adult clinical band B.
	BreastSizeSmallMedium BreastSizeBand = "SMALL_MEDIUM"
	// BreastSizeMedium indicates adult clinical band C.
	BreastSizeMedium BreastSizeBand = "MEDIUM"
	// BreastSizeMediumLarge indicates adult clinical band D.
	BreastSizeMediumLarge BreastSizeBand = "MEDIUM_LARGE"
	// BreastSizeLarge indicates adult clinical band DD/E.
	BreastSizeLarge BreastSizeBand = "LARGE"
	// BreastSizeVeryLarge indicates adult clinical band F/G+.
	BreastSizeVeryLarge BreastSizeBand = "VERY_LARGE"
)

// BreastAgeAppearanceStage enumerates lifespan contour & firmness stages (ADR-0021).
type BreastAgeAppearanceStage string

const (
	// BreastStagePrePubertal indicates pre-thelarche childhood.
	BreastStagePrePubertal BreastAgeAppearanceStage = "PRE_PUBERTAL"
	// BreastStageAdolescentMaturing indicates adolescent Tanner II-V maturation.
	BreastStageAdolescentMaturing BreastAgeAppearanceStage = "ADOLESCENT_MATURING"
	// BreastStageYouthfulFirm indicates peak young-adult dermal elasticity.
	BreastStageYouthfulFirm BreastAgeAppearanceStage = "YOUTHFUL_FIRM"
	// BreastStageMatureBalanced indicates mid-adulthood and parity remodeling.
	BreastStageMatureBalanced BreastAgeAppearanceStage = "MATURE_BALANCED"
	// BreastStagePerimenopausalInvoluting indicates perimenopausal lobular involution.
	BreastStagePerimenopausalInvoluting BreastAgeAppearanceStage = "PERIMENOPAUSAL_INVOLUTING"
	// BreastStagePostmenopausalAtrophic indicates post-menopausal contour.
	BreastStagePostmenopausalAtrophic BreastAgeAppearanceStage = "POSTMENOPAUSAL_ATROPHIC"
)

// BreastAcheSeverity classifies clinical gestational/luteal mastalgia intensity.
type BreastAcheSeverity string

const (
	// BreastAcheNone indicates resting absence of tenderness (0-9).
	BreastAcheNone BreastAcheSeverity = "NONE"
	// BreastAcheMild indicates mild tenderness (10-34).
	BreastAcheMild BreastAcheSeverity = "MILD"
	// BreastAcheModerate indicates moderate tenderness (35-59).
	BreastAcheModerate BreastAcheSeverity = "MODERATE"
	// BreastAcheSevere indicates pronounced mastalgia (60-79).
	BreastAcheSevere BreastAcheSeverity = "SEVERE"
	// BreastAcheAcuteEngorgement indicates peak early postpartum secretory engorgement (80-100).
	BreastAcheAcuteEngorgement BreastAcheSeverity = "ACUTE_ENGORGEMENT"
)

// DesireState enumerates AD&D-style Desire Points states (ADR-0020).
type DesireState string

const (
	// DesireStatePrePubertal indicates < 18 or pre-pubertal child-safety lock (0/0 DP).
	DesireStatePrePubertal DesireState = "PRE_PUBERTAL"
	// DesireStateRefractorySatisfied indicates 0 DP inside male refractory lockout.
	DesireStateRefractorySatisfied DesireState = "REFRACTORY_SATISFIED"
	// DesireStateRefractoryLocked indicates residual DP > 0 inside male refractory lockout.
	DesireStateRefractoryLocked DesireState = "REFRACTORY_LOCKED"
	// DesireStateSatisfied indicates 0 DP (unwilling to start intercourse; male zero erection).
	DesireStateSatisfied DesireState = "SATISFIED"
	// DesireStateLowDesire indicates 1-24% of DP_max.
	DesireStateLowDesire DesireState = "LOW_DESIRE"
	// DesireStateReceptive indicates 25-59% of DP_max.
	DesireStateReceptive DesireState = "RECEPTIVE"
	// DesireStateHighDesire indicates 60-84% of DP_max.
	DesireStateHighDesire DesireState = "HIGH_DESIRE"
	// DesireStatePeakDesire indicates >= 85% of DP_max.
	DesireStatePeakDesire DesireState = "PEAK_DESIRE"
	// DesireStateDeceased indicates character is deceased (0/0 DP).
	DesireStateDeceased DesireState = "DECEASED"
)

// PregnancyOutcome classifies lifecycle outcomes in character_registry.pregnancies.
type PregnancyOutcome string

const (
	// PregnancyOutcomeOngoing indicates active gestation before delivery or loss.
	PregnancyOutcomeOngoing PregnancyOutcome = "ONGOING"
	// PregnancyOutcomeLiveBirth indicates live birth of one or more children.
	PregnancyOutcomeLiveBirth PregnancyOutcome = "LIVE_BIRTH"
	// PregnancyOutcomePrenatalLoss indicates natural prenatal loss prior to live birth.
	PregnancyOutcomePrenatalLoss PregnancyOutcome = "PRENATAL_LOSS"
)

// PrenatalLossStage classifies natural prenatal loss stages.
type PrenatalLossStage string

const (
	// PrenatalLossPreImplantation indicates subclinical loss prior to implantation.
	PrenatalLossPreImplantation PrenatalLossStage = "PRE_IMPLANTATION_LOSS"
	// PrenatalLossEarlyMiscarriage indicates first-trimester clinical loss.
	PrenatalLossEarlyMiscarriage PrenatalLossStage = "EARLY_MISCARRIAGE"
	// PrenatalLossLateMiscarriage indicates second-trimester loss before viability threshold.
	PrenatalLossLateMiscarriage PrenatalLossStage = "LATE_MISCARRIAGE"
	// PrenatalLossStillbirth indicates third-trimester prenatal loss.
	PrenatalLossStillbirth PrenatalLossStage = "STILLBIRTH"
)

// MedicalDrugCode identifies gender-eligible systemic medical drugs.
type MedicalDrugCode string

const (
	// MedicalDrugViagra identifies male-only PDE5 inhibitor.
	MedicalDrugViagra MedicalDrugCode = "VIAGRA"
	// MedicalDrugContraceptionPill identifies female-only hormonal contraception.
	MedicalDrugContraceptionPill MedicalDrugCode = "CONTRACEPTION_PILL"
)

// PartnerBondType classifies non-explicit interpersonal partner bonds.
type PartnerBondType string

const (
	// PartnerBondAcquaintance indicates initial acquaintance.
	PartnerBondAcquaintance PartnerBondType = "ACQUAINTANCE"
	// PartnerBondPartner indicates committed partnership.
	PartnerBondPartner PartnerBondType = "PARTNER"
	// PartnerBondSpouse indicates marital partnership.
	PartnerBondSpouse PartnerBondType = "SPOUSE"
	// PartnerBondCoParent indicates co-parent bond.
	PartnerBondCoParent PartnerBondType = "CO_PARENT"
)

// SimulationScope distinguishes GM-initiated Group simulations from mutual-owner
// off-group Player standalone simulations (Concept §2.10).
type SimulationScope string

const (
	// SimulationScopeGroup indicates a simulation started exclusively by a Group's managing GM.
	SimulationScopeGroup SimulationScope = "GROUP"
	// SimulationScopePlayerStandalone indicates an off-group simulation started by a mutual owner.
	SimulationScopePlayerStandalone SimulationScope = "PLAYER_STANDALONE"
)

// Valid reports whether s is a supported simulation initiation scope.
func (s SimulationScope) Valid() bool {
	return s == SimulationScopeGroup || s == SimulationScopePlayerStandalone
}

// EncounterProtection classifies encounter-level non-pharmacological protection.
type EncounterProtection string

const (
	// EncounterProtectionNone indicates unprotected intercourse.
	EncounterProtectionNone EncounterProtection = "NONE"
	// EncounterProtectionCondom indicates barrier condom protection.
	EncounterProtectionCondom EncounterProtection = "CONDOM"
	// EncounterProtectionWithdrawal indicates coitus interruptus declaration.
	EncounterProtectionWithdrawal EncounterProtection = "WITHDRAWAL"
	// EncounterProtectionDualMethod indicates combined condom and active contraception pill.
	EncounterProtectionDualMethod EncounterProtection = "DUAL_METHOD"
)

// Valid reports whether p is a valid encounter protection classification.
func (p EncounterProtection) Valid() bool {
	switch p {
	case EncounterProtectionNone, EncounterProtectionCondom,
		EncounterProtectionWithdrawal, EncounterProtectionDualMethod:
		return true
	default:
		return false
	}
}

// ParticipationRole distinguishes Player characters from NPCs inside a Group.
type ParticipationRole string

const (
	// ParticipationRolePlayerCharacter indicates a Player-controlled seat.
	ParticipationRolePlayerCharacter ParticipationRole = "PLAYER_CHARACTER"
	// ParticipationRoleNPC indicates a GM-activated or origin-group non-player character.
	ParticipationRoleNPC ParticipationRole = "NPC"
)

// Valid reports whether r is a recognized Group character participation role.
func (r ParticipationRole) Valid() bool {
	return r == ParticipationRolePlayerCharacter || r == ParticipationRoleNPC
}

// ParticipationStatus tracks whether a character's Group participation timeline is open or closed.
type ParticipationStatus string

const (
	// ParticipationStatusActive indicates ongoing participation inside the Group.
	ParticipationStatusActive ParticipationStatus = "ACTIVE"
	// ParticipationStatusDeparted indicates the character departed before Group archival.
	ParticipationStatusDeparted ParticipationStatus = "DEPARTED"
	// ParticipationStatusEnded indicates participation closed by death or Group archival.
	ParticipationStatusEnded ParticipationStatus = "ENDED"
)

// Valid reports whether s is a recognized Group character participation status.
func (s ParticipationStatus) Valid() bool {
	return s == ParticipationStatusActive || s == ParticipationStatusDeparted || s == ParticipationStatusEnded
}

// OwnershipAgreementStatus tracks parental custody agreement resolution for Group-born children.
type OwnershipAgreementStatus string

const (
	// AgreementStatusPending indicates awaiting parental custody decision.
	AgreementStatusPending OwnershipAgreementStatus = "PENDING"
	// AgreementStatusAgreed indicates required parent Players agreed on permanent owner_user_id.
	AgreementStatusAgreed OwnershipAgreementStatus = "AGREED"
	// AgreementStatusContested indicates parental disagreement or erasure closure leaving child as NPC.
	AgreementStatusContested OwnershipAgreementStatus = "CONTESTED"
	// AgreementStatusClosedPrenatalLoss indicates automatic closure after natural prenatal loss.
	AgreementStatusClosedPrenatalLoss OwnershipAgreementStatus = "CLOSED_PRENATAL_LOSS"
)

// Valid reports whether s is a recognized ownership agreement status.
func (s OwnershipAgreementStatus) Valid() bool {
	switch s {
	case AgreementStatusPending, AgreementStatusAgreed,
		AgreementStatusContested, AgreementStatusClosedPrenatalLoss:
		return true
	default:
		return false
	}
}

// HealthIndicatorCode identifies bounded adjustable fields for ApplyHealthAdjustment.
type HealthIndicatorCode string

const (
	// HealthIndicatorHeart adjusts heart_health tier.
	HealthIndicatorHeart HealthIndicatorCode = "HEART_HEALTH"
	// HealthIndicatorMuscle adjusts muscle_condition tier.
	HealthIndicatorMuscle HealthIndicatorCode = "MUSCLE_CONDITION"
	// HealthIndicatorRespiratory adjusts respiratory_health tier.
	HealthIndicatorRespiratory HealthIndicatorCode = "RESPIRATORY_HEALTH"
	// HealthIndicatorMetabolic adjusts metabolic_health tier.
	HealthIndicatorMetabolic HealthIndicatorCode = "METABOLIC_HEALTH"
	// HealthIndicatorImmune adjusts immune_health tier.
	HealthIndicatorImmune HealthIndicatorCode = "IMMUNE_HEALTH"
	// HealthIndicatorSleep adjusts sleep_recovery_quality tier.
	HealthIndicatorSleep HealthIndicatorCode = "SLEEP_RECOVERY_QUALITY"
	// HealthIndicatorStress adjusts stress_level tier.
	HealthIndicatorStress HealthIndicatorCode = "STRESS_LEVEL"
	// HealthIndicatorVaginismus adjusts female pelvic-floor vaginismus state in LIVE_PRIMARY mode.
	HealthIndicatorVaginismus HealthIndicatorCode = "VAGINISMUS"
)

// Valid reports whether c is a supported adjustable health indicator.
func (c HealthIndicatorCode) Valid() bool {
	switch c {
	case HealthIndicatorHeart, HealthIndicatorMuscle, HealthIndicatorRespiratory,
		HealthIndicatorMetabolic, HealthIndicatorImmune, HealthIndicatorSleep,
		HealthIndicatorStress, HealthIndicatorVaginismus:
		return true
	default:
		return false
	}
}

// AttributeKey returns the canonical character_attribute_history attribute_key
// corresponding to c.
func (c HealthIndicatorCode) AttributeKey() string {
	switch c {
	case HealthIndicatorHeart:
		return "heart_health"
	case HealthIndicatorMuscle:
		return "muscle_condition"
	case HealthIndicatorRespiratory:
		return "respiratory_health"
	case HealthIndicatorMetabolic:
		return "metabolic_health"
	case HealthIndicatorImmune:
		return "immune_health"
	case HealthIndicatorSleep:
		return "sleep_recovery_quality"
	case HealthIndicatorStress:
		return "stress_level"
	case HealthIndicatorVaginismus:
		return "vaginismus"
	default:
		return ""
	}
}

// HealthColumn returns the PostgreSQL column name on character_health_profiles
// corresponding to non-vaginismus health indicators.
func (c HealthIndicatorCode) HealthColumn() string {
	switch c {
	case HealthIndicatorHeart, HealthIndicatorMuscle, HealthIndicatorRespiratory,
		HealthIndicatorMetabolic, HealthIndicatorImmune, HealthIndicatorSleep,
		HealthIndicatorStress:
		return c.AttributeKey()
	default:
		return ""
	}
}
