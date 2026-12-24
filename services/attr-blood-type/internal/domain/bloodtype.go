// SPDX-License-Identifier: BSD-3-Clause

package domain

import (
	"fmt"
	"slices"
	"strings"
	"time"
)

const (
	// AttributeKey is the canonical calculator slug registered in
	// sheet-aggregator and DependencyAttributeValue (Concept §4.3).
	AttributeKey = "attr-blood-type"

	// DisplayName is the user-visible character sheet label for blood type.
	DisplayName = "Blood Type"

	// SchemaVersion identifies the attribute calculation contract schema version.
	SchemaVersion = "v1"

	aboChromosomeLocus = "9q34"
	rhdChromosomeLocus = "1p36"

	minCalendarYear = 1
	maxCalendarYear = 9999
)

// BloodType enumerates the eight immutable human Mendelian ABO + RhD
// phenotypes determined permanently at conception or founder generation
// (Concept §2.4–§2.5).
type BloodType string

const (
	// BloodTypeAPos represents phenotype A+ (antigens A and RhD).
	BloodTypeAPos BloodType = "A+"

	// BloodTypeANeg represents phenotype A- (antigen A only).
	BloodTypeANeg BloodType = "A-"

	// BloodTypeBPos represents phenotype B+ (antigens B and RhD).
	BloodTypeBPos BloodType = "B+"

	// BloodTypeBNeg represents phenotype B- (antigen B only).
	BloodTypeBNeg BloodType = "B-"

	// BloodTypeABPos represents phenotype AB+ (antigens A, B, and RhD).
	BloodTypeABPos BloodType = "AB+"

	// BloodTypeABNeg represents phenotype AB- (antigens A and B only).
	BloodTypeABNeg BloodType = "AB-"

	// BloodTypeOPos represents phenotype O+ (antigen RhD only).
	BloodTypeOPos BloodType = "O+"

	// BloodTypeONeg represents phenotype O- (no A, B, or RhD surface antigens).
	BloodTypeONeg BloodType = "O-"
)

// ABOGroup classifies the chromosome 9q34 ABO phenotypic blood group.
type ABOGroup string

const (
	// ABOGroupA represents expressed A surface antigen.
	ABOGroupA ABOGroup = "A"

	// ABOGroupB represents expressed B surface antigen.
	ABOGroupB ABOGroup = "B"

	// ABOGroupAB represents codominantly expressed A and B surface antigens.
	ABOGroupAB ABOGroup = "AB"

	// ABOGroupO represents homozygous recessive absence of A and B antigens.
	ABOGroupO ABOGroup = "O"
)

// RhFactor classifies the chromosome 1p36 RhD surface antigen presence.
type RhFactor string

const (
	// RhFactorPositive indicates expressed RhD antigen (+).
	RhFactorPositive RhFactor = "+"

	// RhFactorNegative indicates homozygous recessive absence of RhD antigen (-).
	RhFactorNegative RhFactor = "-"
)

// Gender classifies immutable biological sex for maternal versus paternal
// compatibility projection (Concept §2.4).
type Gender string

const (
	// GenderFemale represents a biological XX female character.
	GenderFemale Gender = "FEMALE"

	// GenderMale represents a biological XY male character.
	GenderMale Gender = "MALE"
)

// LifecycleState enumerates canonical character biological lifecycle stages
// evaluated by [CalculateBloodType] (Concept §2.3).
type LifecycleState string

const (
	// LifecycleConceived indicates pre-implantation or subclinical conception.
	LifecycleConceived LifecycleState = "CONCEIVED"

	// LifecycleGestating indicates an ongoing clinically recognized gestation.
	LifecycleGestating LifecycleState = "GESTATING"

	// LifecycleAlive indicates a live-born or parentless generated living character.
	LifecycleAlive LifecycleState = "ALIVE"

	// LifecycleDeceased indicates natural post-birth mortality or prenatal loss.
	LifecycleDeceased LifecycleState = "DECEASED"

	// LifecycleUnconceived indicates an effective point-in-time output state
	// when sim_tick precedes conceived_at_sim.
	LifecycleUnconceived LifecycleState = "UNCONCEIVED"
)

// DiscoveryMode governs whether allele genotype digests and unconfirmed
// subclinical states are hidden under REALISTIC_FOG or revealed under
// CLINICAL_TRANSPARENT (Concept §2.9.2).
type DiscoveryMode string

const (
	// DiscoveryModeRealisticFog suppresses raw carrier alleles, unconfirmed
	// maternal RhD sensitization, and subclinical CONCEIVED typing for non-GM views.
	DiscoveryModeRealisticFog DiscoveryMode = "REALISTIC_FOG"

	// DiscoveryModeClinicalTransparent reveals full Mendelian genotype digests
	// and clinical RhD sensitization status.
	DiscoveryModeClinicalTransparent DiscoveryMode = "CLINICAL_TRANSPARENT"
)

// ClimacteriumState classifies female ovarian lifecycle milestones used to
// validate pre-menarche impossibility of maternal RhD sensitization.
type ClimacteriumState string

const (
	// ClimacteriumPreMenarche indicates childhood prior to first menstruation.
	ClimacteriumPreMenarche ClimacteriumState = "PRE_MENARCHE"

	// ClimacteriumReproductive indicates active post-menarche ovulatory years.
	ClimacteriumReproductive ClimacteriumState = "REPRODUCTIVE"

	// ClimacteriumPerimenopausal indicates declining follicular reserve.
	ClimacteriumPerimenopausal ClimacteriumState = "PERIMENOPAUSAL"

	// ClimacteriumClimacteric indicates post-menopausal baseline.
	ClimacteriumClimacteric ClimacteriumState = "CLIMACTERIC"
)

// PrenatalCareTier classifies obstetric care regimes governing routine
// antenatal antibody screening under REALISTIC_FOG (Concept §2.6).
type PrenatalCareTier string

const (
	// PrenatalCareHistorical indicates pre-modern care without routine indirect Coombs screening.
	PrenatalCareHistorical PrenatalCareTier = "HISTORICAL"

	// PrenatalCareStandard indicates modern standard antenatal screening and RhIg care.
	PrenatalCareStandard PrenatalCareTier = "STANDARD"

	// PrenatalCareAdvanced indicates tertiary high-resource screening and RhIg prophylaxis.
	PrenatalCareAdvanced PrenatalCareTier = "ADVANCED"
)

// ClinicalRiskBand summarizes non-graphic obstetric risk used to recognize
// clinically apparent high-risk alloimmunization under REALISTIC_FOG.
type ClinicalRiskBand string

const (
	// ClinicalRiskLow indicates low baseline obstetric risk.
	ClinicalRiskLow ClinicalRiskBand = "LOW"

	// ClinicalRiskModerate indicates moderate obstetric monitoring.
	ClinicalRiskModerate ClinicalRiskBand = "MODERATE"

	// ClinicalRiskElevated indicates elevated obstetric risk.
	ClinicalRiskElevated ClinicalRiskBand = "ELEVATED"

	// ClinicalRiskHigh indicates high obstetric risk (for example, clinically evident RhD alloimmunization).
	ClinicalRiskHigh ClinicalRiskBand = "HIGH"
)

// RhSensitizationStatus classifies female-only maternal RhD alloimmunization
// reporting status without leaking unconfirmed state under REALISTIC_FOG.
type RhSensitizationStatus string

const (
	// RhSensitizationSensitized indicates confirmed maternal anti-D sensitization (Rh- female).
	RhSensitizationSensitized RhSensitizationStatus = "SENSITIZED"

	// RhSensitizationUnsensitized indicates confirmed unsensitized Rh- maternal status.
	RhSensitizationUnsensitized RhSensitizationStatus = "UNSENSITIZED"

	// RhSensitizationUnconfirmed indicates an Rh- female whose antibody status has not
	// been clinically confirmed under REALISTIC_FOG.
	RhSensitizationUnconfirmed RhSensitizationStatus = "UNCONFIRMED"

	// RhSensitizationNotApplicableRhPositive indicates an RhD+ female who cannot develop anti-D antibodies.
	RhSensitizationNotApplicableRhPositive RhSensitizationStatus = "NOT_APPLICABLE_RH_POSITIVE"

	// RhSensitizationNotApplicablePrenatal indicates an unborn or prenatal-loss female fetus.
	RhSensitizationNotApplicablePrenatal RhSensitizationStatus = "NOT_APPLICABLE_PRENATAL"
)

// RhIncompatibilityRisk summarizes maternal-fetal RhD compatibility risk for
// born female characters (Concept §2.6).
type RhIncompatibilityRisk string

const (
	// RhIncompatibilityNone indicates RhD+ maternal status compatible with all fetal Rh factors.
	RhIncompatibilityNone RhIncompatibilityRisk = "NONE"

	// RhIncompatibilitySensitizationEligible indicates confirmed unsensitized Rh- maternal status
	// eligible for RhIg prophylaxis when carrying an Rh+ fetus.
	RhIncompatibilitySensitizationEligible RhIncompatibilityRisk = "SENSITIZATION_ELIGIBLE"

	// RhIncompatibilityHighSensitized indicates confirmed sensitized Rh- maternal status carrying
	// elevated second-trimester and late fetal loss hazard for Rh+ pregnancies.
	RhIncompatibilityHighSensitized RhIncompatibilityRisk = "HIGH_SENSITIZED"

	// RhIncompatibilityUnconfirmedRhNegative indicates Rh- maternal status prior to clinical
	// antibody confirmation under REALISTIC_FOG.
	RhIncompatibilityUnconfirmedRhNegative RhIncompatibilityRisk = "UNCONFIRMED_RH_NEGATIVE"
)

// ABOIncompatibilityRisk summarizes maternal-fetal ABO compatibility risk for
// born female characters.
type ABOIncompatibilityRisk string

const (
	// ABOIncompatibilityNone indicates AB maternal status carrying neither anti-A nor anti-B antibodies.
	ABOIncompatibilityNone ABOIncompatibilityRisk = "NONE"

	// ABOIncompatibilityMinor indicates A or B maternal status with minor non-matching fetal ABO mismatch potential.
	ABOIncompatibilityMinor ABOIncompatibilityRisk = "MINOR"

	// ABOIncompatibilityMildToModerate indicates O maternal status carrying IgG anti-A and anti-B antibodies.
	ABOIncompatibilityMildToModerate ABOIncompatibilityRisk = "MILD_TO_MODERATE"
)

// PaternalRhDTransmission summarizes a male character's Mendelian RhD allele
// transmission potential without spoiling unrevealed carrier zygosity under
// REALISTIC_FOG.
type PaternalRhDTransmission string

const (
	// PaternalRhDNoneNegative indicates an Rh- (d/d) male transmitting only recessive d alleles.
	PaternalRhDNoneNegative PaternalRhDTransmission = "NONE_NEGATIVE"

	// PaternalRhDPossiblePositive indicates an Rh+ male whose DD vs. Dd zygosity is concealed or absent.
	PaternalRhDPossiblePositive PaternalRhDTransmission = "POSSIBLE_POSITIVE"

	// PaternalRhDObligatePositive indicates a clinically revealed homozygous DD male (100% D transmission).
	PaternalRhDObligatePositive PaternalRhDTransmission = "OBLIGATE_POSITIVE"

	// PaternalRhDHeterozygousHalf indicates a clinically revealed heterozygous Dd male (50% D / 50% d transmission).
	PaternalRhDHeterozygousHalf PaternalRhDTransmission = "HETEROZYGOUS_50_PERCENT"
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

// PregnancyEvidence captures point-in-time observable obstetric context used
// strictly to determine whether maternal RhD antibody screening has clinically
// confirmed rh_sensitized under REALISTIC_FOG.
type PregnancyEvidence struct {
	StartedAtSim           time.Time
	ResolvedAtSim          *time.Time
	PrenatalCareTier       PrenatalCareTier
	RiskBand               ClinicalRiskBand
	IsClinicallyRecognized bool
}

// GenomeDigestInput carries optional diploid ABO and RhD allele codes from
// character_registry.character_genomes via GenomeSummaryDigest.
type GenomeDigestInput struct {
	GenomeSchemaVersion string
	ABOAlleles          string
	RhDAlleles          string
}

// FemaleReproductionInput carries female-specific reproductive metadata from
// CharacterStateSnapshot.FemaleReproduction. Ignored and suppressed when
// [BloodTypeInput.Gender] is [GenderMale].
type FemaleReproductionInput struct {
	ClimacteriumState ClimacteriumState
	LiveBirthParity   int32
	RhSensitized      bool
}

// BloodTypeInput supplies validated identity, genetic digest, reproductive,
// and discovery-mode context to [CalculateBloodType].
type BloodTypeInput struct {
	SimTime             time.Time
	ConceivedAtSim      *time.Time
	DateOfBirth         *SimDate
	DateOfDeath         *SimDate
	GenomeDigest        *GenomeDigestInput
	FemaleReproduction  *FemaleReproductionInput
	ActivePregnancy     *PregnancyEvidence
	ObstetricHistory    []PregnancyEvidence
	Gender              Gender
	BloodType           BloodType
	LifecycleState      LifecycleState
	DiscoveryMode       DiscoveryMode
	IsGMSupervisoryView bool
}

// GenotypeDigest captures the Mendelian ABO (I^A/I^B/i, chromosome 9q34) and
// RhD (D/d, chromosome 1p36) allele genotype summary revealed strictly when
// permitted by discovery_mode or GM supervisory view.
type GenotypeDigest struct {
	PossibleABOGenotypes []string
	PossibleRhDGenotypes []string
	ABOChromosome        string
	RhDChromosome        string
	Source               string
	Digest               string
	ABOGenotype          string
	RhDGenotype          string
	ABOAllelesCode       string
	RhDAllelesCode       string
	ABOZygosity          string
	RhDZygosity          string
	GenomeSchemaVersion  string
}

// MaternalSensitization reports female-only maternal RhD alloimmunization
// status. Strictly nil for [GenderMale] characters. When Confirmed is false
// under REALISTIC_FOG, RhSensitized is nil so unconfirmed status never leaks.
type MaternalSensitization struct {
	RhSensitized *bool
	Status       RhSensitizationStatus
	Applicable   bool
	Confirmed    bool
}

// MaternalCompatibility captures structured maternal-fetal RhD, ABO, and
// non-O vascular compatibility indicators for born [GenderFemale] characters.
// Strictly nil for [GenderMale] and prenatal characters.
type MaternalCompatibility struct {
	RhIgProphylaxisRelevant               *bool
	CompatibleFetalRhFactors              []string
	IncompatibleFetalRhFactors            []string
	CompatibleFetalABOGroups              []string
	PotentiallyIncompatibleFetalABOGroups []string
	OverallBand                           string
	RhIncompatibilityRisk                 RhIncompatibilityRisk
	ABOIncompatibilityRisk                ABOIncompatibilityRisk
	RhIncompatibilityPossible             bool
	ABOIncompatibilityPossible            bool
	NonOVascularPredisposition            bool
}

// PaternalCompatibility captures structured paternal Mendelian RhD and ABO
// transmission compatibility indicators for born [GenderMale] characters while
// strictly excluding all maternal-only sensitization fields.
type PaternalCompatibility struct {
	PossibleTransmittedABOAlleles []string
	RhDPositiveTransmission       PaternalRhDTransmission
	CanConceiveRhPositiveFetus    bool
}

// BloodTypeResult holds the complete deterministic projection produced by
// [CalculateBloodType].
type BloodTypeResult struct {
	Genotype                *GenotypeDigest
	MaternalSensitization   *MaternalSensitization
	MaternalCompatibility   *MaternalCompatibility
	PaternalCompatibility   *PaternalCompatibility
	SurfaceAntigens         []string
	PlasmaAntibodies        []string
	RBCCompatibleDonors     []string
	RBCCompatibleRecipients []string
	BloodType               BloodType
	ABOGroup                ABOGroup
	RhFactor                RhFactor
	Gender                  Gender
	EffectiveLifecycleState LifecycleState
	DiscoveryMode           DiscoveryMode
	FormattedValue          string
	ConfidenceOrRange       string
	SummaryLine             string
	Applicable              bool
	BloodTypeConfirmed      bool
	FogFiltered             bool
	GenotypeRevealed        bool
	IsRhPositive            bool
	IsNonOGroup             bool
}

type bloodTypeSpec struct {
	abo              ABOGroup
	rh               RhFactor
	surfaceAntigens  []string
	plasmaAntibodies []string
	hasA             bool
	hasB             bool
	hasRhD           bool
}

type aboAlleleSpec struct {
	group               ABOGroup
	notation            string
	zygosity            string
	transmissibleAllele []string
}

type rhdAlleleSpec struct {
	factor               RhFactor
	notation             string
	zygosity             string
	paternalTransmission PaternalRhDTransmission
}

var orderedBloodTypes = []BloodType{
	BloodTypeONeg,
	BloodTypeOPos,
	BloodTypeANeg,
	BloodTypeAPos,
	BloodTypeBNeg,
	BloodTypeBPos,
	BloodTypeABNeg,
	BloodTypeABPos,
}

var bloodTypeCatalog = map[BloodType]bloodTypeSpec{
	BloodTypeAPos: {
		abo:              ABOGroupA,
		rh:               RhFactorPositive,
		surfaceAntigens:  []string{"A", "RhD"},
		plasmaAntibodies: []string{"Anti-B"},
		hasA:             true,
		hasRhD:           true,
	},
	BloodTypeANeg: {
		abo:              ABOGroupA,
		rh:               RhFactorNegative,
		surfaceAntigens:  []string{"A"},
		plasmaAntibodies: []string{"Anti-B"},
		hasA:             true,
	},
	BloodTypeBPos: {
		abo:              ABOGroupB,
		rh:               RhFactorPositive,
		surfaceAntigens:  []string{"B", "RhD"},
		plasmaAntibodies: []string{"Anti-A"},
		hasB:             true,
		hasRhD:           true,
	},
	BloodTypeBNeg: {
		abo:              ABOGroupB,
		rh:               RhFactorNegative,
		surfaceAntigens:  []string{"B"},
		plasmaAntibodies: []string{"Anti-A"},
		hasB:             true,
	},
	BloodTypeABPos: {
		abo:              ABOGroupAB,
		rh:               RhFactorPositive,
		surfaceAntigens:  []string{"A", "B", "RhD"},
		plasmaAntibodies: []string{},
		hasA:             true,
		hasB:             true,
		hasRhD:           true,
	},
	BloodTypeABNeg: {
		abo:              ABOGroupAB,
		rh:               RhFactorNegative,
		surfaceAntigens:  []string{"A", "B"},
		plasmaAntibodies: []string{},
		hasA:             true,
		hasB:             true,
	},
	BloodTypeOPos: {
		abo:              ABOGroupO,
		rh:               RhFactorPositive,
		surfaceAntigens:  []string{"RhD"},
		plasmaAntibodies: []string{"Anti-A", "Anti-B"},
		hasRhD:           true,
	},
	BloodTypeONeg: {
		abo:              ABOGroupO,
		rh:               RhFactorNegative,
		surfaceAntigens:  []string{},
		plasmaAntibodies: []string{"Anti-A", "Anti-B"},
	},
}

var aboAlleleCatalog = map[string]aboAlleleSpec{
	"AA": {group: ABOGroupA, notation: "I^A / I^A", zygosity: "HOMOZYGOUS", transmissibleAllele: []string{"I^A"}},
	"AO": {group: ABOGroupA, notation: "I^A / i", zygosity: "HETEROZYGOUS", transmissibleAllele: []string{"I^A", "i"}},
	"BB": {group: ABOGroupB, notation: "I^B / I^B", zygosity: "HOMOZYGOUS", transmissibleAllele: []string{"I^B"}},
	"BO": {group: ABOGroupB, notation: "I^B / i", zygosity: "HETEROZYGOUS", transmissibleAllele: []string{"I^B", "i"}},
	"AB": {group: ABOGroupAB, notation: "I^A / I^B", zygosity: "CODOMINANT", transmissibleAllele: []string{"I^A", "I^B"}},
	"OO": {group: ABOGroupO, notation: "i / i", zygosity: "HOMOZYGOUS", transmissibleAllele: []string{"i"}},
}

var rhdAlleleCatalog = map[string]rhdAlleleSpec{
	"DD": {factor: RhFactorPositive, notation: "D / D", zygosity: "HOMOZYGOUS_DOMINANT", paternalTransmission: PaternalRhDObligatePositive},
	"Dd": {factor: RhFactorPositive, notation: "D / d", zygosity: "HETEROZYGOUS", paternalTransmission: PaternalRhDHeterozygousHalf},
	"dd": {factor: RhFactorNegative, notation: "d / d", zygosity: "HOMOZYGOUS_RECESSIVE", paternalTransmission: PaternalRhDNoneNegative},
}

// CalculateBloodType deterministically projects a character's immutable
// Mendelian ABO + RhD blood type, discovery-mode-gated diploid allele genotype
// digest (I^A/I^B/i on 9q34, D/d on 1p36), REALISTIC_FOG-safe maternal
// rh_sensitized status for Rh- females (strictly suppressed for males), and
// structured maternal-fetal / paternal compatibility indicators.
func CalculateBloodType(in BloodTypeInput) (BloodTypeResult, error) {
	spec, aboCode, rhdCode, err := validateBloodTypeInput(in)
	if err != nil {
		return BloodTypeResult{}, err
	}

	discovery := in.DiscoveryMode
	if discovery == "" {
		discovery = DiscoveryModeRealisticFog
	}
	revealClinical := discovery == DiscoveryModeClinicalTransparent || in.IsGMSupervisoryView

	simTime := in.SimTime.UTC()
	simDate := simDateFromTimeUTC(simTime)

	// Guard against querying before conception without leaking future genetics.
	if in.ConceivedAtSim != nil && simTime.Before(in.ConceivedAtSim.UTC()) {
		return BloodTypeResult{
			Gender:                  in.Gender,
			EffectiveLifecycleState: LifecycleUnconceived,
			DiscoveryMode:           discovery,
			FormattedValue:          "N/A",
			ConfidenceOrRange:       "Not Yet Conceived",
			SummaryLine:             "Character is not yet conceived at the requested simulation tick.",
			Applicable:              false,
		}, nil
	}

	effLifecycle, isBorn := resolveEffectiveLifecycle(in, simDate)
	if err = validateFemaleBiologicalConsistency(in, spec, isBorn); err != nil {
		return BloodTypeResult{}, err
	}

	// Subclinical CONCEIVED embryos are unconfirmed prior to clinical recognition
	// under REALISTIC_FOG; withhold phenotype and alleles for non-GM views.
	if effLifecycle == LifecycleConceived && !revealClinical {
		return BloodTypeResult{
			Gender:                  in.Gender,
			EffectiveLifecycleState: effLifecycle,
			DiscoveryMode:           discovery,
			FormattedValue:          "Unconfirmed (Prenatal)",
			ConfidenceOrRange:       "Prenatal (Pre-confirmation)",
			SummaryLine:             "Prenatal blood group is not yet clinically confirmed under Realistic Fog.",
			Applicable:              true,
			BloodTypeConfirmed:      false,
			FogFiltered:             true,
		}, nil
	}

	fogFiltered := false
	var genotype *GenotypeDigest
	genotypeRevealed := false
	if revealClinical {
		schemaVer := ""
		if in.GenomeDigest != nil {
			schemaVer = strings.TrimSpace(in.GenomeDigest.GenomeSchemaVersion)
		}
		gd := buildGenotypeDigest(spec, aboCode, rhdCode, schemaVer)
		genotype = &gd
		genotypeRevealed = true
	} else if aboCode != "" || rhdCode != "" {
		fogFiltered = true
	}

	donors, recipients := computeRBCCompatibility(spec)
	res := BloodTypeResult{
		Genotype:                genotype,
		SurfaceAntigens:         slices.Clone(spec.surfaceAntigens),
		PlasmaAntibodies:        slices.Clone(spec.plasmaAntibodies),
		RBCCompatibleDonors:     donors,
		RBCCompatibleRecipients: recipients,
		BloodType:               in.BloodType,
		ABOGroup:                spec.abo,
		RhFactor:                spec.rh,
		Gender:                  in.Gender,
		EffectiveLifecycleState: effLifecycle,
		DiscoveryMode:           discovery,
		FormattedValue:          string(in.BloodType),
		Applicable:              true,
		BloodTypeConfirmed:      true,
		FogFiltered:             fogFiltered,
		GenotypeRevealed:        genotypeRevealed,
		IsRhPositive:            spec.hasRhD,
		IsNonOGroup:             spec.abo != ABOGroupO,
	}

	switch in.Gender {
	case GenderFemale:
		sens, compat, sensFog := buildFemaleCompatibility(in, spec, isBorn, revealClinical, simTime)
		res.MaternalSensitization = &sens
		res.MaternalCompatibility = compat
		if sensFog {
			res.FogFiltered = true
		}
	case GenderMale:
		// Strictly suppress all maternal-only sensitization fields for males.
		if isBorn {
			pat := buildPaternalCompatibility(spec, rhdCode, aboCode, revealClinical)
			res.PaternalCompatibility = &pat
		}
	}

	res.ConfidenceOrRange = buildConfidenceOrRange(res)
	res.SummaryLine = buildSummaryLine(res, isBorn)
	return res, nil
}

func validateBloodTypeInput(in BloodTypeInput) (bloodTypeSpec, string, string, error) {
	if in.SimTime.IsZero() {
		return bloodTypeSpec{}, "", "", fmt.Errorf("%w: sim_tick.sim_time must be set", ErrInvalidArgument)
	}
	spec, ok := bloodTypeCatalog[in.BloodType]
	if !ok {
		return bloodTypeSpec{}, "", "", fmt.Errorf("%w: unsupported blood_type %q", ErrInvalidArgument, in.BloodType)
	}
	switch in.Gender {
	case GenderFemale, GenderMale:
	default:
		return bloodTypeSpec{}, "", "", fmt.Errorf("%w: unsupported gender %q", ErrInvalidArgument, in.Gender)
	}
	switch in.LifecycleState {
	case LifecycleConceived, LifecycleGestating, LifecycleAlive, LifecycleDeceased:
	default:
		return bloodTypeSpec{}, "", "", fmt.Errorf("%w: unsupported lifecycle_state %q", ErrInvalidArgument, in.LifecycleState)
	}
	switch in.DiscoveryMode {
	case "", DiscoveryModeRealisticFog, DiscoveryModeClinicalTransparent:
	default:
		return bloodTypeSpec{}, "", "", fmt.Errorf("%w: unsupported discovery_mode %q", ErrInvalidArgument, in.DiscoveryMode)
	}
	if err := validateCalendarDates(in); err != nil {
		return bloodTypeSpec{}, "", "", err
	}
	if in.FemaleReproduction != nil {
		if err := validateClimacteriumState(in.FemaleReproduction.ClimacteriumState); err != nil {
			return bloodTypeSpec{}, "", "", err
		}
		if in.FemaleReproduction.LiveBirthParity < 0 {
			return bloodTypeSpec{}, "", "", fmt.Errorf("%w: live_birth_parity must be non-negative", ErrInvalidArgument)
		}
	}
	if in.ActivePregnancy != nil {
		if err := validatePregnancyEvidence("active_pregnancy", *in.ActivePregnancy); err != nil {
			return bloodTypeSpec{}, "", "", err
		}
	}
	for i, p := range in.ObstetricHistory {
		if err := validatePregnancyEvidence(fmt.Sprintf("obstetric_history[%d]", i), p); err != nil {
			return bloodTypeSpec{}, "", "", err
		}
	}

	aboCode, rhdCode, err := validateGenomeDigest(in.BloodType, spec, in.GenomeDigest)
	if err != nil {
		return bloodTypeSpec{}, "", "", err
	}
	return spec, aboCode, rhdCode, nil
}

func validateCalendarDates(in BloodTypeInput) error {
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
	return nil
}

func validateClimacteriumState(st ClimacteriumState) error {
	switch st {
	case "", ClimacteriumPreMenarche, ClimacteriumReproductive, ClimacteriumPerimenopausal, ClimacteriumClimacteric:
		return nil
	default:
		return fmt.Errorf("%w: unsupported climacterium_state %q", ErrInvalidArgument, st)
	}
}

func validatePregnancyEvidence(field string, p PregnancyEvidence) error {
	if p.StartedAtSim.IsZero() {
		return fmt.Errorf("%w: %s.started_at_sim must be set", ErrInvalidArgument, field)
	}
	if p.ResolvedAtSim != nil {
		if p.ResolvedAtSim.IsZero() {
			return fmt.Errorf("%w: %s.resolved_at_sim must not be zero when provided", ErrInvalidArgument, field)
		}
		if p.ResolvedAtSim.UTC().Before(p.StartedAtSim.UTC()) {
			return fmt.Errorf("%w: %s.resolved_at_sim must not precede started_at_sim", ErrInvalidArgument, field)
		}
	}
	switch p.PrenatalCareTier {
	case "", PrenatalCareHistorical, PrenatalCareStandard, PrenatalCareAdvanced:
	default:
		return fmt.Errorf("%w: %s unsupported prenatal_care_tier %q", ErrInvalidArgument, field, p.PrenatalCareTier)
	}
	switch p.RiskBand {
	case "", ClinicalRiskLow, ClinicalRiskModerate, ClinicalRiskElevated, ClinicalRiskHigh:
	default:
		return fmt.Errorf("%w: %s unsupported risk_band %q", ErrInvalidArgument, field, p.RiskBand)
	}
	return nil
}

func validateGenomeDigest(bt BloodType, spec bloodTypeSpec, gd *GenomeDigestInput) (string, string, error) {
	if gd == nil {
		return "", "", nil
	}

	aboCode := strings.TrimSpace(gd.ABOAlleles)
	if aboCode != "" {
		aSpec, ok := aboAlleleCatalog[aboCode]
		if !ok {
			return "", "", fmt.Errorf("%w: unsupported abo_alleles %q (expected AA, AO, BB, BO, AB, or OO)", ErrInvalidArgument, aboCode)
		}
		if aSpec.group != spec.abo {
			return "", "", fmt.Errorf("%w: abo_alleles %q expresses group %s, inconsistent with blood_type %s", ErrInvalidArgument, aboCode, aSpec.group, bt)
		}
	}

	rhdCode := strings.TrimSpace(gd.RhDAlleles)
	if rhdCode != "" {
		rSpec, ok := rhdAlleleCatalog[rhdCode]
		if !ok {
			return "", "", fmt.Errorf("%w: unsupported rhd_alleles %q (expected DD, Dd, or dd)", ErrInvalidArgument, rhdCode)
		}
		if rSpec.factor != spec.rh {
			return "", "", fmt.Errorf("%w: rhd_alleles %q expresses RhD%s, inconsistent with blood_type %s", ErrInvalidArgument, rhdCode, rSpec.factor, bt)
		}
	}

	return aboCode, rhdCode, nil
}

func resolveEffectiveLifecycle(in BloodTypeInput, simDate SimDate) (LifecycleState, bool) {
	hasPastDeath := in.DateOfDeath != nil && !simDate.before(*in.DateOfDeath)
	hasFutureBirth := in.DateOfBirth != nil && simDate.before(*in.DateOfBirth)

	switch in.LifecycleState {
	case LifecycleConceived:
		return LifecycleConceived, false
	case LifecycleGestating:
		return LifecycleGestating, false
	case LifecycleAlive:
		if hasFutureBirth {
			return LifecycleConceived, false
		}
		return LifecycleAlive, true
	case LifecycleDeceased:
		if hasFutureBirth {
			return LifecycleConceived, false
		}
		// Distinguish prenatal loss (conceived without birth date) from post-birth death.
		if in.DateOfBirth == nil && in.ConceivedAtSim != nil {
			if in.DateOfDeath != nil && !hasPastDeath {
				return LifecycleConceived, false
			}
			return LifecycleDeceased, false
		}
		if in.DateOfDeath != nil && !hasPastDeath {
			return LifecycleAlive, true
		}
		return LifecycleDeceased, true
	default:
		return in.LifecycleState, false
	}
}

func validateFemaleBiologicalConsistency(in BloodTypeInput, spec bloodTypeSpec, isBorn bool) error {
	if in.Gender != GenderFemale || in.FemaleReproduction == nil || !in.FemaleReproduction.RhSensitized {
		return nil
	}
	if !isBorn {
		return fmt.Errorf("%w: rh_sensitized cannot be true for a prenatal character", ErrInvalidArgument)
	}
	if spec.hasRhD {
		return fmt.Errorf("%w: rh_sensitized cannot be true for RhD-positive blood_type %s", ErrInvalidArgument, in.BloodType)
	}
	if in.FemaleReproduction.ClimacteriumState == ClimacteriumPreMenarche {
		return fmt.Errorf("%w: rh_sensitized cannot be true for a PRE_MENARCHE character", ErrInvalidArgument)
	}
	return nil
}

func buildGenotypeDigest(spec bloodTypeSpec, aboCode, rhdCode, schemaVer string) GenotypeDigest {
	aboNotation, aboPossible, resolvedABOCode, aboZygosity := resolveABOGenotype(spec.abo, aboCode)
	rhdNotation, rhdPossible, resolvedRhDCode, rhdZygosity := resolveRhDGenotype(spec.rh, rhdCode)

	source := "PHENOTYPE_INFERRED"
	switch {
	case aboCode != "" && rhdCode != "":
		source = "GENOME_DIGEST"
	case aboCode != "" || rhdCode != "":
		source = "PARTIAL_GENOME_DIGEST"
	}

	return GenotypeDigest{
		PossibleABOGenotypes: aboPossible,
		PossibleRhDGenotypes: rhdPossible,
		ABOChromosome:        aboChromosomeLocus,
		RhDChromosome:        rhdChromosomeLocus,
		Source:               source,
		Digest:               fmt.Sprintf("%s ; %s", aboNotation, rhdNotation),
		ABOGenotype:          aboNotation,
		RhDGenotype:          rhdNotation,
		ABOAllelesCode:       resolvedABOCode,
		RhDAllelesCode:       resolvedRhDCode,
		ABOZygosity:          aboZygosity,
		RhDZygosity:          rhdZygosity,
		GenomeSchemaVersion:  schemaVer,
	}
}

func resolveABOGenotype(group ABOGroup, code string) (notation string, possible []string, resolvedCode, zygosity string) {
	if code != "" {
		aSpec := aboAlleleCatalog[code]
		return aSpec.notation, []string{aSpec.notation}, code, aSpec.zygosity
	}
	switch group {
	case ABOGroupAB:
		aSpec := aboAlleleCatalog["AB"]
		return aSpec.notation, []string{aSpec.notation}, "AB", aSpec.zygosity
	case ABOGroupO:
		aSpec := aboAlleleCatalog["OO"]
		return aSpec.notation, []string{aSpec.notation}, "OO", aSpec.zygosity
	case ABOGroupA:
		return "I^A / ?", []string{"I^A / I^A", "I^A / i"}, "", ""
	case ABOGroupB:
		return "I^B / ?", []string{"I^B / I^B", "I^B / i"}, "", ""
	default:
		return "", nil, "", ""
	}
}

func resolveRhDGenotype(factor RhFactor, code string) (notation string, possible []string, resolvedCode, zygosity string) {
	if code != "" {
		rSpec := rhdAlleleCatalog[code]
		return rSpec.notation, []string{rSpec.notation}, code, rSpec.zygosity
	}
	if factor == RhFactorNegative {
		rSpec := rhdAlleleCatalog["dd"]
		return rSpec.notation, []string{rSpec.notation}, "dd", rSpec.zygosity
	}
	return "D / ?", []string{"D / D", "D / d"}, "", ""
}

func computeRBCCompatibility(target bloodTypeSpec) (donors, recipients []string) {
	donors = make([]string, 0, len(orderedBloodTypes))
	recipients = make([]string, 0, len(orderedBloodTypes))
	for _, candidate := range orderedBloodTypes {
		candSpec := bloodTypeCatalog[candidate]
		if canReceiveRBC(target, candSpec) {
			donors = append(donors, string(candidate))
		}
		if canReceiveRBC(candSpec, target) {
			recipients = append(recipients, string(candidate))
		}
	}
	return donors, recipients
}

func canReceiveRBC(recipient, donor bloodTypeSpec) bool {
	if donor.hasA && !recipient.hasA {
		return false
	}
	if donor.hasB && !recipient.hasB {
		return false
	}
	if donor.hasRhD && !recipient.hasRhD {
		return false
	}
	return true
}

func buildFemaleCompatibility(
	in BloodTypeInput,
	spec bloodTypeSpec,
	isBorn, revealClinical bool,
	simTime time.Time,
) (MaternalSensitization, *MaternalCompatibility, bool) {
	if !isBorn {
		return MaternalSensitization{
			Status:     RhSensitizationNotApplicablePrenatal,
			Applicable: false,
			Confirmed:  true,
		}, nil, false
	}

	aboPossible, aboRisk, compatABO, incompatABO := evaluateMaternalABOCompatibility(spec.abo)
	nonOVascular := spec.abo != ABOGroupO

	if spec.hasRhD {
		rhigNeeded := false
		overallBand := "STANDARD"
		if spec.abo == ABOGroupO {
			overallBand = "STANDARD_MINOR_ABO_WATCH"
		}
		return MaternalSensitization{
			Status:     RhSensitizationNotApplicableRhPositive,
			Applicable: false,
			Confirmed:  true,
		}, &MaternalCompatibility{
			RhIgProphylaxisRelevant:               &rhigNeeded,
			CompatibleFetalRhFactors:              []string{"+", "-"},
			IncompatibleFetalRhFactors:            []string{},
			CompatibleFetalABOGroups:              compatABO,
			PotentiallyIncompatibleFetalABOGroups: incompatABO,
			OverallBand:                           overallBand,
			RhIncompatibilityRisk:                 RhIncompatibilityNone,
			ABOIncompatibilityRisk:                aboRisk,
			RhIncompatibilityPossible:             false,
			ABOIncompatibilityPossible:            aboPossible,
			NonOVascularPredisposition:            nonOVascular,
		}, false
	}

	// RhD-negative born female: evaluate clinical confirmation strictly from
	// observable non-secret context so REALISTIC_FOG leaks zero bits when unconfirmed.
	confirmed := hasClinicalRhSensitizationConfirmation(in, revealClinical, simTime)
	if !confirmed {
		return MaternalSensitization{
			RhSensitized: nil,
			Status:       RhSensitizationUnconfirmed,
			Applicable:   true,
			Confirmed:    false,
		}, &MaternalCompatibility{
			RhIgProphylaxisRelevant:               nil,
			CompatibleFetalRhFactors:              []string{"-"},
			IncompatibleFetalRhFactors:            []string{"+"},
			CompatibleFetalABOGroups:              compatABO,
			PotentiallyIncompatibleFetalABOGroups: incompatABO,
			OverallBand:                           "RH_NEGATIVE_MONITORING_UNCONFIRMED",
			RhIncompatibilityRisk:                 RhIncompatibilityUnconfirmedRhNegative,
			ABOIncompatibilityRisk:                aboRisk,
			RhIncompatibilityPossible:             true,
			ABOIncompatibilityPossible:            aboPossible,
			NonOVascularPredisposition:            nonOVascular,
		}, true
	}

	sensitized := in.FemaleReproduction != nil && in.FemaleReproduction.RhSensitized
	sensCopy := sensitized
	if sensitized {
		rhigNeeded := false
		return MaternalSensitization{
			RhSensitized: &sensCopy,
			Status:       RhSensitizationSensitized,
			Applicable:   true,
			Confirmed:    true,
		}, &MaternalCompatibility{
			RhIgProphylaxisRelevant:               &rhigNeeded,
			CompatibleFetalRhFactors:              []string{"-"},
			IncompatibleFetalRhFactors:            []string{"+"},
			CompatibleFetalABOGroups:              compatABO,
			PotentiallyIncompatibleFetalABOGroups: incompatABO,
			OverallBand:                           "HIGH_RH_ALLOIMMUNIZATION_RISK",
			RhIncompatibilityRisk:                 RhIncompatibilityHighSensitized,
			ABOIncompatibilityRisk:                aboRisk,
			RhIncompatibilityPossible:             true,
			ABOIncompatibilityPossible:            aboPossible,
			NonOVascularPredisposition:            nonOVascular,
		}, false
	}

	rhigNeeded := true
	return MaternalSensitization{
		RhSensitized: &sensCopy,
		Status:       RhSensitizationUnsensitized,
		Applicable:   true,
		Confirmed:    true,
	}, &MaternalCompatibility{
		RhIgProphylaxisRelevant:               &rhigNeeded,
		CompatibleFetalRhFactors:              []string{"-"},
		IncompatibleFetalRhFactors:            []string{"+"},
		CompatibleFetalABOGroups:              compatABO,
		PotentiallyIncompatibleFetalABOGroups: incompatABO,
		OverallBand:                           "RH_NEGATIVE_PROPHYLAXIS_INDICATED",
		RhIncompatibilityRisk:                 RhIncompatibilitySensitizationEligible,
		ABOIncompatibilityRisk:                aboRisk,
		RhIncompatibilityPossible:             true,
		ABOIncompatibilityPossible:            aboPossible,
		NonOVascularPredisposition:            nonOVascular,
	}, false
}

// hasClinicalRhSensitizationConfirmation reports whether an Rh- female's
// maternal RhD sensitization status is clinically observable at simTime.
// It deliberately ignores FemaleReproduction.RhSensitized so unconfirmed
// sensitized and unsensitized states remain indistinguishable under REALISTIC_FOG.
func hasClinicalRhSensitizationConfirmation(in BloodTypeInput, revealClinical bool, simTime time.Time) bool {
	if revealClinical {
		return true
	}
	if in.FemaleReproduction != nil && in.FemaleReproduction.ClimacteriumState == ClimacteriumPreMenarche {
		return true
	}
	if in.ActivePregnancy != nil && pregnancyConfirmsRhScreen(*in.ActivePregnancy, simTime, false) {
		return true
	}
	for _, p := range in.ObstetricHistory {
		if pregnancyConfirmsRhScreen(p, simTime, true) {
			return true
		}
	}
	return false
}

func pregnancyConfirmsRhScreen(p PregnancyEvidence, simTime time.Time, requireResolvedOnOrBefore bool) bool {
	if !p.IsClinicallyRecognized {
		return false
	}
	if p.StartedAtSim.UTC().After(simTime) {
		return false
	}
	if requireResolvedOnOrBefore && p.ResolvedAtSim != nil && p.ResolvedAtSim.UTC().After(simTime) {
		return false
	}
	return p.PrenatalCareTier == PrenatalCareStandard ||
		p.PrenatalCareTier == PrenatalCareAdvanced ||
		p.RiskBand == ClinicalRiskHigh
}

func evaluateMaternalABOCompatibility(group ABOGroup) (possible bool, risk ABOIncompatibilityRisk, compatible, incompatible []string) {
	switch group {
	case ABOGroupO:
		return true, ABOIncompatibilityMildToModerate, []string{"O"}, []string{"A", "B", "AB"}
	case ABOGroupA:
		return true, ABOIncompatibilityMinor, []string{"A", "O"}, []string{"B", "AB"}
	case ABOGroupB:
		return true, ABOIncompatibilityMinor, []string{"B", "O"}, []string{"A", "AB"}
	default:
		return false, ABOIncompatibilityNone, []string{"A", "B", "AB", "O"}, []string{}
	}
}

func buildPaternalCompatibility(spec bloodTypeSpec, rhdCode, aboCode string, revealClinical bool) PaternalCompatibility {
	transmission := PaternalRhDNoneNegative
	if spec.hasRhD {
		transmission = PaternalRhDPossiblePositive
		if revealClinical && rhdCode != "" {
			transmission = rhdAlleleCatalog[rhdCode].paternalTransmission
		}
	}

	var transmittedABO []string
	if revealClinical {
		switch {
		case aboCode != "":
			transmittedABO = slices.Clone(aboAlleleCatalog[aboCode].transmissibleAllele)
		case spec.abo == ABOGroupAB:
			transmittedABO = []string{"I^A", "I^B"}
		case spec.abo == ABOGroupO:
			transmittedABO = []string{"i"}
		}
	}

	return PaternalCompatibility{
		PossibleTransmittedABOAlleles: transmittedABO,
		RhDPositiveTransmission:       transmission,
		CanConceiveRhPositiveFetus:    spec.hasRhD,
	}
}

func buildConfidenceOrRange(res BloodTypeResult) string {
	if res.GenotypeRevealed && res.Genotype != nil {
		return fmt.Sprintf("Genotype: %s (ABO %s, RhD %s)",
			res.Genotype.Digest, res.Genotype.ABOChromosome, res.Genotype.RhDChromosome)
	}
	return "ABO/RhD Phenotype (Mendelian immutable)"
}

func buildSummaryLine(res BloodTypeResult, isBorn bool) string {
	prefix := fmt.Sprintf("Immutable %s phenotype", res.BloodType)
	if res.GenotypeRevealed && res.Genotype != nil {
		prefix = fmt.Sprintf("%s (%s)", prefix, res.Genotype.Digest)
	}
	if !isBorn {
		return fmt.Sprintf("%s; prenatal stage.", prefix)
	}

	if res.Gender == GenderMale {
		if res.PaternalCompatibility == nil {
			return fmt.Sprintf("%s.", prefix)
		}
		switch res.PaternalCompatibility.RhDPositiveTransmission {
		case PaternalRhDObligatePositive:
			return fmt.Sprintf("%s; paternal RhD+ transmission is obligate (100%% D alleles).", prefix)
		case PaternalRhDHeterozygousHalf:
			return fmt.Sprintf("%s; paternal RhD+ transmission is heterozygous (50%% D / 50%% d alleles).", prefix)
		case PaternalRhDPossiblePositive:
			return fmt.Sprintf("%s; paternal RhD+ factor can transmit RhD+ alleles.", prefix)
		default:
			return fmt.Sprintf("%s; paternal RhD- factor transmits only recessive d alleles.", prefix)
		}
	}

	if res.MaternalSensitization == nil {
		return fmt.Sprintf("%s.", prefix)
	}
	switch res.MaternalSensitization.Status {
	case RhSensitizationSensitized:
		return fmt.Sprintf("%s; maternal RhD sensitization is confirmed (high RhD+ fetal incompatibility risk).", prefix)
	case RhSensitizationUnsensitized:
		return fmt.Sprintf("%s; maternal RhD status is unsensitized (RhIg prophylaxis relevant for RhD+ pregnancies).", prefix)
	case RhSensitizationUnconfirmed:
		return fmt.Sprintf("%s; maternal RhD antibody status is unconfirmed pending clinical screening.", prefix)
	default:
		return fmt.Sprintf("%s; RhD-positive maternal status carries no anti-D incompatibility risk.", prefix)
	}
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
