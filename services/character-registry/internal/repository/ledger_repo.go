// SPDX-License-Identifier: BSD-3-Clause

package repository

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ladrost/princesspink/libs/crypto"
	"github.com/ladrost/princesspink/libs/uuid"
	"github.com/ladrost/princesspink/services/character-registry/internal/domain"
)

const aadTimeLayout = "2006-01-02T15:04:05.000000Z"

// RegistryRepo implements encrypted PostgreSQL 19+ persistence for Bounded
// Context 4 (`character_registry.*`), including append-only temporal history
// writes, point-in-time state loading, and transactional encrypted outbox
// queueing.
type RegistryRepo struct {
	pool       txBeginner
	keyRing    *crypto.KeyRing
	gametesKEK *crypto.KEKPrivateKey
	outbox     *OutboxStore
}

// NewRegistryRepo constructs a [RegistryRepo] backed by pool, schema DEK keyRing,
// and isolated SQLite gamete Root KEK gametesKEK (ADR-0024).
func NewRegistryRepo(pool *pgxpool.Pool, keyRing *crypto.KeyRing, gametesKEK *crypto.KEKPrivateKey) (*RegistryRepo, error) {
	if pool == nil {
		return nil, fmt.Errorf("%w: postgres pool must not be nil", domain.ErrInvalidArgument)
	}
	return newRegistryRepo(pool, keyRing, gametesKEK)
}

func newRegistryRepo(db txBeginner, keyRing *crypto.KeyRing, gametesKEK *crypto.KEKPrivateKey) (*RegistryRepo, error) {
	if db == nil {
		return nil, fmt.Errorf("%w: database handle must not be nil", domain.ErrInvalidArgument)
	}
	if keyRing == nil {
		return nil, fmt.Errorf("%w: schema keyRing must not be nil", domain.ErrInvalidArgument)
	}
	outbox, err := newOutboxStore(db, keyRing)
	if err != nil {
		return nil, err
	}
	return &RegistryRepo{
		pool:       db,
		keyRing:    keyRing,
		gametesKEK: gametesKEK,
		outbox:     outbox,
	}, nil
}

// AppendHistoryParams configures one atomic append to
// character_registry.character_attribute_history with optional transactional
// outbox event emission.
type AppendHistoryParams struct {
	CharacterID                  uuid.UUID
	SourceGroupID                *uuid.UUID
	PregnancyID                  *uuid.UUID
	EffectiveAtSim               time.Time
	AttributeDomain              domain.AttributeDomain
	AttributeKey                 string
	PreviousValueJSON            []byte
	NewValueJSON                 []byte
	ChangeSource                 domain.HistoryChangeSource
	IsReappearancePregnancyWrite bool
	ServiceVersion               string
	OutboxBuilder                func(entry domain.AttributeHistoryEntry) (*domain.OutboxEvent, error)
}

// AppendAttributeHistory atomically locks the target character row, enforces
// REPLAY_IMMUTABLE and Concept §2.8.3 invariants, seals ciphertext values via
// ScopedColumnAAD, appends the immutable history entry, synchronizes frontier
// profile columns when applicable, and enqueues any paired outbox event.
func (r *RegistryRepo) AppendAttributeHistory(ctx context.Context, p AppendHistoryParams) (domain.AttributeHistoryEntry, error) {
	if r == nil || r.pool == nil || r.keyRing == nil {
		return domain.AttributeHistoryEntry{}, fmt.Errorf("%w: registry repository is not initialized", domain.ErrFailedPrecondition)
	}
	if p.CharacterID.IsNil() {
		return domain.AttributeHistoryEntry{}, fmt.Errorf("%w: character_id must not be nil", domain.ErrInvalidArgument)
	}

	effectiveAt := p.EffectiveAtSim.UTC().Truncate(time.Microsecond)
	var result domain.AttributeHistoryEntry

	err := withTx(ctx, r.pool, pgx.ReadCommitted, func(txCtx context.Context, tx pgx.Tx) error {
		identity, err := r.loadCharacterIdentityTx(txCtx, tx, p.CharacterID, true)
		if err != nil {
			return err
		}
		entry, err := r.appendAttributeHistoryTx(txCtx, tx, identity, p, effectiveAt)
		if err != nil {
			return err
		}
		result = entry
		return nil
	})
	if err != nil {
		return domain.AttributeHistoryEntry{}, err
	}
	return result, nil
}

func (r *RegistryRepo) appendAttributeHistoryTx(
	txCtx context.Context,
	tx pgx.Tx,
	identity domain.CharacterIdentity,
	p AppendHistoryParams,
	effectiveAt time.Time,
) (domain.AttributeHistoryEntry, error) {
	activeLiveGroupID, err := loadActiveLiveGroupID(txCtx, tx, p.CharacterID)
	if err != nil {
		return domain.AttributeHistoryEntry{}, err
	}

	var priorRh bool
	if identity.Gender == domain.GenderFemale {
		priorRh, err = loadFemaleRhSensitized(txCtx, tx, p.CharacterID)
		if err != nil {
			return domain.AttributeHistoryEntry{}, err
		}
	}

	var preg *domain.PregnancyRecord
	if p.PregnancyID != nil {
		loadedPreg, loadErr := loadPregnancyByID(txCtx, tx, *p.PregnancyID)
		if loadErr != nil {
			return domain.AttributeHistoryEntry{}, loadErr
		}
		preg = &loadedPreg
	}

	if valErr := domain.ValidateHistoryAppend(domain.AppendHistoryInput{
		Identity:                     identity,
		ActiveLiveGroupID:            activeLiveGroupID,
		PriorRhSensitized:            priorRh,
		Pregnancy:                    preg,
		SourceGroupID:                p.SourceGroupID,
		PregnancyID:                  p.PregnancyID,
		EffectiveAtSim:               effectiveAt,
		AttributeDomain:              p.AttributeDomain,
		AttributeKey:                 p.AttributeKey,
		PreviousValueJSON:            p.PreviousValueJSON,
		NewValueJSON:                 p.NewValueJSON,
		ChangeSource:                 p.ChangeSource,
		IsReappearancePregnancyWrite: p.IsReappearancePregnancyWrite,
		ServiceVersion:               p.ServiceVersion,
	}); valErr != nil {
		return domain.AttributeHistoryEntry{}, valErr
	}

	historyID, err := uuid.NewV7()
	if err != nil {
		return domain.AttributeHistoryEntry{}, fmt.Errorf("generate attribute history uuidv7: %w", err)
	}

	var prevEnc []byte
	if len(p.PreviousValueJSON) > 0 {
		prevEnc, err = r.keyRing.Seal(txCtx, historyValueAAD("previous_value_enc", historyID, p.CharacterID, p.AttributeKey, effectiveAt), p.PreviousValueJSON)
		if err != nil {
			return domain.AttributeHistoryEntry{}, fmt.Errorf("seal previous_value_enc: %w", err)
		}
	}
	newEnc, err := r.keyRing.Seal(txCtx, historyValueAAD("new_value_enc", historyID, p.CharacterID, p.AttributeKey, effectiveAt), p.NewValueJSON)
	if err != nil {
		return domain.AttributeHistoryEntry{}, fmt.Errorf("seal new_value_enc: %w", err)
	}

	const insertSQL = `
		INSERT INTO character_registry.character_attribute_history (
			id, character_id, source_group_id, pregnancy_id, effective_at_sim,
			attribute_domain, attribute_key, previous_value_enc, new_value_enc,
			change_source, is_reappearance_pregnancy_write, service_version
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)
		RETURNING recorded_at
	`
	var recordedAt time.Time
	if scanErr := tx.QueryRow(
		txCtx,
		insertSQL,
		historyID,
		p.CharacterID,
		p.SourceGroupID,
		p.PregnancyID,
		effectiveAt,
		string(p.AttributeDomain),
		p.AttributeKey,
		prevEnc,
		newEnc,
		string(p.ChangeSource),
		p.IsReappearancePregnancyWrite,
		p.ServiceVersion,
	).Scan(&recordedAt); scanErr != nil {
		return domain.AttributeHistoryEntry{}, fmt.Errorf("insert character_attribute_history: %w", mapPGError(scanErr))
	}

	if syncErr := syncFrontierAfterAppend(txCtx, tx, identity, p, effectiveAt); syncErr != nil {
		return domain.AttributeHistoryEntry{}, syncErr
	}

	result := domain.AttributeHistoryEntry{
		ID:                           historyID,
		CharacterID:                  p.CharacterID,
		SourceGroupID:                p.SourceGroupID,
		PregnancyID:                  p.PregnancyID,
		EffectiveAtSim:               effectiveAt,
		AttributeDomain:              p.AttributeDomain,
		AttributeKey:                 p.AttributeKey,
		PreviousValueJSON:            p.PreviousValueJSON,
		NewValueJSON:                 p.NewValueJSON,
		ChangeSource:                 p.ChangeSource,
		IsReappearancePregnancyWrite: p.IsReappearancePregnancyWrite,
		ServiceVersion:               p.ServiceVersion,
		RecordedAt:                   recordedAt.UTC(),
	}

	if p.OutboxBuilder != nil {
		evt, buildErr := p.OutboxBuilder(result)
		if buildErr != nil {
			return domain.AttributeHistoryEntry{}, buildErr
		}
		if evt != nil {
			if _, enqErr := r.outbox.enqueue(txCtx, tx, *evt); enqErr != nil {
				return domain.AttributeHistoryEntry{}, enqErr
			}
		}
	}
	return result, nil
}

// LoadStateParams specifies parameters for loading point-in-time state from PostgreSQL.
type LoadStateParams struct {
	CharacterID         uuid.UUID
	AtSim               time.Time
	GroupID             *uuid.UUID
	DiscoveryMode       domain.DiscoveryMode
	IncludeGenomeDigest bool
	DesireCurveVersion  string
	MammaryCurveVersion string
}

// LoadCharacterStateInput reads all point-in-time encrypted records up to
// p.AtSim and converts them into a [domain.StateReconstructionInput] ready for
// [domain.ReconstructStateAtSimTick].
func (r *RegistryRepo) LoadCharacterStateInput(ctx context.Context, p LoadStateParams) (domain.StateReconstructionInput, error) {
	if r == nil || r.pool == nil || r.keyRing == nil {
		return domain.StateReconstructionInput{}, fmt.Errorf("%w: registry repository is not initialized", domain.ErrFailedPrecondition)
	}
	if p.CharacterID.IsNil() {
		return domain.StateReconstructionInput{}, fmt.Errorf("%w: character_id must not be nil", domain.ErrInvalidArgument)
	}
	if p.AtSim.IsZero() {
		return domain.StateReconstructionInput{}, fmt.Errorf("%w: at_sim must be set", domain.ErrInvalidArgument)
	}

	var out domain.StateReconstructionInput
	err := withTx(ctx, r.pool, pgx.RepeatableRead, func(txCtx context.Context, tx pgx.Tx) error {
		var loadErr error
		out, loadErr = r.loadCharacterStateInputTx(txCtx, tx, p, false, false)
		return loadErr
	})
	if err != nil {
		return domain.StateReconstructionInput{}, err
	}
	return out, nil
}

func (r *RegistryRepo) loadCharacterStateInputTx(
	txCtx context.Context,
	tx pgx.Tx,
	p LoadStateParams,
	forUpdate bool,
	includeFutureObstetrics bool,
) (domain.StateReconstructionInput, error) {
	cutoff := p.AtSim.UTC().Truncate(time.Microsecond)
	identity, err := r.loadCharacterIdentityTx(txCtx, tx, p.CharacterID, forUpdate)
	if err != nil {
		return domain.StateReconstructionInput{}, err
	}
	if pErr := attachParents(txCtx, tx, &identity); pErr != nil {
		return domain.StateReconstructionInput{}, pErr
	}

	activeLiveGroupID, err := loadActiveLiveGroupID(txCtx, tx, p.CharacterID)
	if err != nil {
		return domain.StateReconstructionInput{}, err
	}

	history, err := r.loadHistoryUpTo(txCtx, tx, p.CharacterID, cutoff)
	if err != nil {
		return domain.StateReconstructionInput{}, err
	}

	var pregnancies []domain.PregnancyRecord
	if includeFutureObstetrics {
		pregnancies, err = loadAllPregnancies(txCtx, tx, p.CharacterID)
	} else {
		pregnancies, err = loadPregnanciesUpTo(txCtx, tx, p.CharacterID, cutoff)
	}
	if err != nil {
		return domain.StateReconstructionInput{}, err
	}

	health, err := loadHealthProfile(txCtx, tx, p.CharacterID)
	if err != nil {
		return domain.StateReconstructionInput{}, err
	}

	intercourse, err := loadIntercourseProfile(txCtx, tx, p.CharacterID)
	if err != nil {
		return domain.StateReconstructionInput{}, err
	}

	var (
		femaleRepro *domain.FemaleReproductiveProfile
		maleRepro   *domain.MaleReproductiveProfile
		breastProf  *domain.BreastProfile
		cycles      []domain.MenstruationCycle
		ejacs       []time.Time
	)
	if identity.Gender == domain.GenderFemale {
		femaleRepro, err = loadFemaleProfile(txCtx, tx, p.CharacterID)
		if err != nil {
			return domain.StateReconstructionInput{}, err
		}
		breastProf, err = r.loadBreastProfile(txCtx, tx, p.CharacterID)
		if err != nil {
			return domain.StateReconstructionInput{}, err
		}
		if includeFutureObstetrics {
			cycles, err = loadAllCycles(txCtx, tx, p.CharacterID)
		} else {
			cycles, err = loadCyclesUpTo(txCtx, tx, p.CharacterID, domain.SimDateFromTimeUTC(cutoff))
		}
		if err != nil {
			return domain.StateReconstructionInput{}, err
		}
	} else {
		maleRepro, err = r.loadMaleProfile(txCtx, tx, p.CharacterID)
		if err != nil {
			return domain.StateReconstructionInput{}, err
		}
		ejacs, err = loadEjaculationsUpTo(txCtx, tx, p.CharacterID, cutoff)
		if err != nil {
			return domain.StateReconstructionInput{}, err
		}
	}

	drugs, err := loadDrugsUpTo(txCtx, tx, p.CharacterID, cutoff)
	if err != nil {
		return domain.StateReconstructionInput{}, err
	}

	var bonds []domain.PartnerBond
	var checkpoint *domain.GroupDesireCheckpoint
	if p.GroupID != nil {
		bonds, err = loadPartnerBondsUpTo(txCtx, tx, *p.GroupID, p.CharacterID, cutoff)
		if err != nil {
			return domain.StateReconstructionInput{}, err
		}
		checkpoint, err = loadGroupDesireCheckpoint(txCtx, tx, *p.GroupID, p.CharacterID)
		if err != nil {
			return domain.StateReconstructionInput{}, err
		}
	}

	var genome *domain.GenomeSummary
	if p.IncludeGenomeDigest {
		genome, err = r.loadGenomeSummary(txCtx, tx, p.CharacterID)
		if err != nil {
			return domain.StateReconstructionInput{}, err
		}
	}

	return domain.StateReconstructionInput{
		Identity:              identity,
		AtSim:                 cutoff,
		GroupID:               p.GroupID,
		ActiveLiveGroupID:     activeLiveGroupID,
		DiscoveryMode:         p.DiscoveryMode,
		IncludeGenomeDigest:   p.IncludeGenomeDigest,
		Genome:                genome,
		BaselineHealth:        health,
		BaselineIntercourse:   intercourse,
		BaselineFemaleRepro:   femaleRepro,
		BaselineMaleRepro:     maleRepro,
		BaselineBreast:        breastProf,
		History:               history,
		Pregnancies:           pregnancies,
		MenstruationCycles:    cycles,
		MedicalDrugs:          drugs,
		PartnerBonds:          bonds,
		GroupDesireCheckpoint: checkpoint,
		EjaculationTimestamps: ejacs,
		DesireCurveVersion:    p.DesireCurveVersion,
		MammaryCurveVersion:   p.MammaryCurveVersion,
	}, nil
}

// CreateCharacterParams carries typed initial identity and profile data for
// persisting a character in character_registry.characters (primarily used by
// integration harnesses and seeding/creation flows).
type CreateCharacterParams struct {
	Identity         domain.CharacterIdentity
	BreastProfile    *domain.BreastProfile
	FemaleProfile    *domain.FemaleReproductiveProfile
	MaleProfile      *domain.MaleReproductiveProfile
	HealthProfile    *domain.HealthProfile
	Intercourse      *domain.IntercourseProfile
	Genome           *domain.GenomeSummary
	RawDiploidDNA    []byte
	RawVisualPrefs   map[string]any
	EggReserveURI    string
	EggReserveRawDEK []byte
	InitialEggCount  int
}

// CreateCharacter persists a character and optional gender/genome/egg-reserve
// rows in a single atomic transaction, sealing all encrypted columns with
// ppenc1 AEAD and wrapping egg-reserve DEKs under SQLITE_GAMETES_KEK_FILE.
func (r *RegistryRepo) CreateCharacter(ctx context.Context, p CreateCharacterParams) error {
	if r == nil || r.pool == nil || r.keyRing == nil {
		return fmt.Errorf("%w: registry repository is not initialized", domain.ErrFailedPrecondition)
	}
	if p.Identity.ID.IsNil() {
		return fmt.Errorf("%w: character_id must not be nil", domain.ErrInvalidArgument)
	}

	return withTx(ctx, r.pool, pgx.ReadCommitted, func(txCtx context.Context, tx pgx.Tx) error {
		var nameEnc []byte
		if strings.TrimSpace(p.Identity.Name) != "" {
			var err error
			nameEnc, err = r.keyRing.Seal(txCtx, crypto.ColumnAAD(schemaName, "characters", "name_enc", p.Identity.ID.String()), []byte(p.Identity.Name))
			if err != nil {
				return fmt.Errorf("seal characters.name_enc: %w", err)
			}
		}

		var dobPtr, dodPtr *time.Time
		if p.Identity.DateOfBirth != nil {
			t := p.Identity.DateOfBirth.ToTimeUTC()
			dobPtr = &t
		}
		if p.Identity.DateOfDeath != nil {
			t := p.Identity.DateOfDeath.ToTimeUTC()
			dodPtr = &t
		}
		var causePtr *string
		if p.Identity.NaturalCauseCategory != "" {
			s := string(p.Identity.NaturalCauseCategory)
			causePtr = &s
		}

		const insertCharSQL = `
			INSERT INTO character_registry.characters (
				id, owner_user_id, origin_group_id, creation_source, name_enc,
				gender, blood_type, lifecycle_state, life_simulation_status,
				simulated_until_sim, conceived_at_sim, date_of_birth, date_of_death,
				natural_cause_category, height_cm, weight_kg
			)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16)
		`
		if _, err := tx.Exec(
			txCtx,
			insertCharSQL,
			p.Identity.ID,
			p.Identity.OwnerUserID,
			p.Identity.OriginGroupID,
			string(p.Identity.CreationSource),
			nameEnc,
			string(p.Identity.Gender),
			string(p.Identity.BloodType),
			string(p.Identity.LifecycleState),
			string(p.Identity.LifeSimulationStatus),
			p.Identity.SimulatedUntilSim,
			p.Identity.ConceivedAtSim,
			dobPtr,
			dodPtr,
			causePtr,
			p.Identity.HeightCM,
			p.Identity.WeightKG,
		); err != nil {
			return fmt.Errorf("insert character_registry.characters: %w", mapPGError(err))
		}

		if p.Identity.MotherID != nil {
			if _, err := tx.Exec(txCtx, `
				INSERT INTO character_registry.character_parents (child_character_id, parent_role, parent_character_id)
				VALUES ($1, 'MOTHER', $2)
			`, p.Identity.ID, *p.Identity.MotherID); err != nil {
				return fmt.Errorf("insert MOTHER parent edge: %w", mapPGError(err))
			}
		}
		if p.Identity.FatherID != nil {
			if _, err := tx.Exec(txCtx, `
				INSERT INTO character_registry.character_parents (child_character_id, parent_role, parent_character_id)
				VALUES ($1, 'FATHER', $2)
			`, p.Identity.ID, *p.Identity.FatherID); err != nil {
				return fmt.Errorf("insert FATHER parent edge: %w", mapPGError(err))
			}
		}

		if p.Genome != nil {
			dna := p.RawDiploidDNA
			if len(dna) == 0 {
				dna = []byte("diploid-23-pair")
			}
			dnaEnc, err := r.keyRing.Seal(txCtx, crypto.ColumnAAD(schemaName, "character_genomes", "diploid_dna_enc", p.Identity.ID.String()), dna)
			if err != nil {
				return err
			}
			riskJSON, marshalErr := json.Marshal(map[string]any{
				"pigmentation_trait_digest":     p.Genome.PigmentationTraitDigest,
				"height_polygenic_score":        p.Genome.HeightPolygenicScore,
				"has_breast_cancer_risk_marker": p.Genome.HasBreastCancerRiskMarker,
			})
			if marshalErr != nil {
				return fmt.Errorf("marshal genetic_risk_markers_enc: %w", marshalErr)
			}
			riskEnc, err := r.keyRing.Seal(txCtx, crypto.ColumnAAD(schemaName, "character_genomes", "genetic_risk_markers_enc", p.Identity.ID.String()), riskJSON)
			if err != nil {
				return err
			}
			if _, err := tx.Exec(txCtx, `
				INSERT INTO character_registry.character_genomes (
					character_id, diploid_dna_enc, genetic_risk_markers_enc,
					abo_alleles, rhd_alleles, chromosomal_viability_score,
					lethal_recessive_load, genome_schema_version, service_version
				)
				VALUES ($1, $2, $3, $4, $5, 1.0, 0.0, $6, '0.1.0')
			`, p.Identity.ID, dnaEnc, riskEnc, p.Genome.ABOAlleles, p.Genome.RhDAlleles, p.Genome.GenomeSchemaVersion); err != nil {
				return fmt.Errorf("insert character_genomes: %w", mapPGError(err))
			}
		}

		if p.HealthProfile != nil {
			rpEnc, err := r.keyRing.Seal(txCtx, crypto.ColumnAAD(schemaName, "character_health_profiles", "rp_lifestyle_profile_enc", p.Identity.ID.String()), []byte("{}"))
			if err != nil {
				return err
			}
			if _, err := tx.Exec(txCtx, `
				INSERT INTO character_registry.character_health_profiles (
					character_id, heart_health, waking_heart_rate_bpm, muscle_condition,
					blood_pressure_systolic_mmhg, blood_pressure_diastolic_mmhg, respiratory_health,
					vo2_max_ml_kg_min, metabolic_health, immune_health, sleep_recovery_quality,
					stress_level, rp_lifestyle_profile_enc, updated_at_sim
				)
				VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14)
			`,
				p.Identity.ID, p.HealthProfile.HeartHealth, p.HealthProfile.WakingHeartRateBPM,
				p.HealthProfile.MuscleCondition, p.HealthProfile.BloodPressureSystolicMMHg,
				p.HealthProfile.BloodPressureDiastolicMMHg, p.HealthProfile.RespiratoryHealth,
				p.HealthProfile.VO2MaxMLKgMin, p.HealthProfile.MetabolicHealth,
				p.HealthProfile.ImmuneHealth, p.HealthProfile.SleepRecoveryQuality,
				p.HealthProfile.StressLevel, rpEnc, p.HealthProfile.UpdatedAtSim.UTC(),
			); err != nil {
				return fmt.Errorf("insert character_health_profiles: %w", mapPGError(err))
			}
		}

		if p.Intercourse != nil {
			if _, err := tx.Exec(txCtx, `
				INSERT INTO character_registry.character_intercourse_profiles (
					character_id, fertility_score, libido_score, intercourse_stamina,
					desire_points_max, desire_points_current, desire_genetic_temperament,
					last_desire_updated_at_sim, desire_curve_version, updated_at_sim
				)
				VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
			`,
				p.Identity.ID, p.Intercourse.FertilityScore, p.Intercourse.LibidoScore,
				p.Intercourse.IntercourseStamina, p.Intercourse.DesirePointsMax,
				p.Intercourse.DesirePointsCurrent, p.Intercourse.DesireGeneticTemperament,
				p.Intercourse.LastDesireUpdatedAtSim.UTC(), p.Intercourse.DesireCurveVersion,
				p.Intercourse.UpdatedAtSim.UTC(),
			); err != nil {
				return fmt.Errorf("insert character_intercourse_profiles: %w", mapPGError(err))
			}
		}

		if p.FemaleProfile != nil {
			var mStart, ovDate, climDate *time.Time
			if p.FemaleProfile.DateOfFirstMenstruation != nil {
				t := p.FemaleProfile.DateOfFirstMenstruation.ToTimeUTC()
				mStart = &t
			}
			if p.FemaleProfile.DateOfFirstOvulation != nil {
				t := p.FemaleProfile.DateOfFirstOvulation.ToTimeUTC()
				ovDate = &t
			}
			if p.FemaleProfile.ClimacteriumDate != nil {
				t := p.FemaleProfile.ClimacteriumDate.ToTimeUTC()
				climDate = &t
			}
			if _, err := tx.Exec(txCtx, `
				INSERT INTO character_registry.character_female_reproductive_profiles (
					character_id, rh_sensitized, date_of_first_menstruation,
					date_of_first_ovulation, climacterium_state, climacterium_date,
					vaginismus, lubrication_quality, updated_at_sim
				)
				VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
			`,
				p.Identity.ID, p.FemaleProfile.RhSensitized, mStart, ovDate,
				string(p.FemaleProfile.ClimacteriumState), climDate,
				p.FemaleProfile.Vaginismus, p.FemaleProfile.LubricationQuality,
				p.FemaleProfile.UpdatedAtSim.UTC(),
			); err != nil {
				return fmt.Errorf("insert character_female_reproductive_profiles: %w", mapPGError(err))
			}
		}

		if p.MaleProfile != nil {
			var fertDate *time.Time
			if p.MaleProfile.DateOfFirstFertility != nil {
				t := p.MaleProfile.DateOfFirstFertility.ToTimeUTC()
				fertDate = &t
			}
			var visEnc []byte
			if len(p.RawVisualPrefs) > 0 || p.MaleProfile.PreferredBreastSizeBand != "" {
				prefs := map[string]any{
					"preferred_breast_size_band":  string(p.MaleProfile.PreferredBreastSizeBand),
					"breast_preference_tolerance": p.MaleProfile.BreastPreferenceTolerance,
					"breast_visual_salience":      p.MaleProfile.BreastVisualSalience,
				}
				rawPrefs, marshalErr := json.Marshal(prefs)
				if marshalErr != nil {
					return fmt.Errorf("marshal visual_preferences_enc: %w", marshalErr)
				}
				var err error
				visEnc, err = r.keyRing.Seal(txCtx, crypto.ColumnAAD(schemaName, "character_male_reproductive_profiles", "visual_preferences_enc", p.Identity.ID.String()), rawPrefs)
				if err != nil {
					return err
				}
			}
			if _, err := tx.Exec(txCtx, `
				INSERT INTO character_registry.character_male_reproductive_profiles (
					character_id, date_of_first_fertility, erection_quality,
					ejaculation_quality, refractory_period_minutes, desire_refractory_until_sim,
					visual_preferences_enc, updated_at_sim
				)
				VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
			`,
				p.Identity.ID, fertDate, p.MaleProfile.ErectionQuality,
				p.MaleProfile.EjaculationQuality, p.MaleProfile.RefractoryPeriodMinutes,
				p.MaleProfile.DesireRefractoryUntilSim, visEnc, p.MaleProfile.UpdatedAtSim.UTC(),
			); err != nil {
				return fmt.Errorf("insert character_male_reproductive_profiles: %w", mapPGError(err))
			}
		}

		if p.BreastProfile != nil {
			acheSev := p.BreastProfile.BreastAcheSeverity
			if acheSev == "" {
				acheSev = domain.BreastAcheNone
			}
			riskRaw := []byte(strconv.FormatFloat(float64(p.BreastProfile.BreastCancerGeneticRisk), 'f', 4, 32))
			riskEnc, err := r.keyRing.Seal(txCtx, crypto.ColumnAAD(schemaName, "character_breast_profiles", "breast_cancer_genetic_risk_enc", p.Identity.ID.String()), riskRaw)
			if err != nil {
				return err
			}
			if _, err := tx.Exec(txCtx, `
				INSERT INTO character_registry.character_breast_profiles (
					character_id, breast_genetic_baseline, breast_tissue_elasticity_gene,
					fibroglandular_density_gene, breast_cancer_genetic_risk_enc,
					breast_volume_ml, breast_size_band, breast_age_appearance_stage,
					breast_firmness_index, pregnancy_volume_delta_ml, breast_ache_severity,
					breast_ache_score, mammary_curve_version, updated_at_sim
				)
				VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14)
			`,
				p.Identity.ID, p.BreastProfile.BreastGeneticBaseline,
				p.BreastProfile.BreastTissueElasticityGene, p.BreastProfile.FibroglandularDensityGene,
				riskEnc, p.BreastProfile.BreastVolumeML, string(p.BreastProfile.BreastSizeBand),
				string(p.BreastProfile.BreastAgeAppearanceStage), p.BreastProfile.BreastFirmnessIndex,
				p.BreastProfile.PregnancyVolumeDeltaML, string(acheSev),
				p.BreastProfile.BreastAcheScore, p.BreastProfile.MammaryCurveVersion,
				p.BreastProfile.UpdatedAtSim.UTC(),
			); err != nil {
				return fmt.Errorf("insert character_breast_profiles: %w", mapPGError(err))
			}
		}

		if p.EggReserveURI != "" && len(p.EggReserveRawDEK) > 0 {
			wrappedDEK, err := WrapGameteArtifactDEK(r.gametesKEK, "egg_reserve", p.Identity.ID, p.EggReserveRawDEK)
			if err != nil {
				return err
			}
			createdAtSim := time.Now().UTC()
			if p.Identity.DateOfBirth != nil {
				createdAtSim = p.Identity.DateOfBirth.ToTimeUTC()
			}
			if _, err := tx.Exec(txCtx, `
				INSERT INTO character_registry.character_egg_reserves (
					character_id, initial_egg_count, remaining_egg_count,
					sqlite_artifact_uri, artifact_dek_wrapped, archive_tier, created_at_sim
				)
				VALUES ($1, $2, $2, $3, $4, 'HOT', $5)
			`, p.Identity.ID, p.InitialEggCount, p.EggReserveURI, wrappedDEK, createdAtSim); err != nil {
				return fmt.Errorf("insert character_egg_reserves: %w", mapPGError(err))
			}
		}
		return nil
	})
}

func (r *RegistryRepo) loadCharacterIdentityTx(ctx context.Context, tx pgx.Tx, charID uuid.UUID, forUpdate bool) (domain.CharacterIdentity, error) {
	query := `
		SELECT id, owner_user_id, origin_group_id, creation_source, name_enc,
		       gender, blood_type, lifecycle_state, life_simulation_status,
		       simulated_until_sim, conceived_at_sim, date_of_birth, date_of_death,
		       natural_cause_category, height_cm, weight_kg
		FROM character_registry.characters
		WHERE id = $1
	`
	if forUpdate {
		query += ` FOR UPDATE`
	}

	var (
		id            domain.CharacterIdentity
		creationStr   string
		nameEnc       []byte
		genderStr     string
		bloodStr      string
		lifecycleStr  string
		lifeStatusStr string
		dobPtr        *time.Time
		dodPtr        *time.Time
		causePtr      *string
	)
	if err := tx.QueryRow(ctx, query, charID).Scan(
		&id.ID,
		&id.OwnerUserID,
		&id.OriginGroupID,
		&creationStr,
		&nameEnc,
		&genderStr,
		&bloodStr,
		&lifecycleStr,
		&lifeStatusStr,
		&id.SimulatedUntilSim,
		&id.ConceivedAtSim,
		&dobPtr,
		&dodPtr,
		&causePtr,
		&id.HeightCM,
		&id.WeightKG,
	); err != nil {
		return domain.CharacterIdentity{}, mapPGError(err)
	}

	id.CreationSource = domain.CreationSource(creationStr)
	id.Gender = domain.Gender(genderStr)
	id.BloodType = domain.BloodType(bloodStr)
	id.LifecycleState = domain.LifecycleState(lifecycleStr)
	id.LifeSimulationStatus = domain.LifeSimulationStatus(lifeStatusStr)
	if dobPtr != nil {
		d := domain.SimDateFromTimeUTC(*dobPtr)
		id.DateOfBirth = &d
	}
	if dodPtr != nil {
		d := domain.SimDateFromTimeUTC(*dodPtr)
		id.DateOfDeath = &d
	}
	if causePtr != nil {
		id.NaturalCauseCategory = domain.NaturalCauseCategory(*causePtr)
	}
	if len(nameEnc) > 0 {
		plain, err := r.keyRing.Open(ctx, crypto.ColumnAAD(schemaName, "characters", "name_enc", charID.String()), nameEnc)
		if err != nil {
			return domain.CharacterIdentity{}, fmt.Errorf("decrypt characters.name_enc for %s: %w", charID, err)
		}
		id.Name = string(plain)
	}
	return id, nil
}

func attachParents(ctx context.Context, tx pgx.Tx, id *domain.CharacterIdentity) error {
	rows, err := tx.Query(ctx, `
		SELECT parent_role, parent_character_id
		FROM character_registry.character_parents
		WHERE child_character_id = $1
	`, id.ID)
	if err != nil {
		return fmt.Errorf("query character_parents: %w", mapPGError(err))
	}
	defer rows.Close()
	for rows.Next() {
		var role string
		var pid uuid.UUID
		if scanErr := rows.Scan(&role, &pid); scanErr != nil {
			return scanErr
		}
		pCopy := pid
		switch role {
		case "MOTHER":
			id.MotherID = &pCopy
		case "FATHER":
			id.FatherID = &pCopy
		}
	}
	return rows.Err()
}

func loadActiveLiveGroupID(ctx context.Context, tx pgx.Tx, charID uuid.UUID) (*uuid.UUID, error) {
	var gid uuid.UUID
	err := tx.QueryRow(ctx, `
		SELECT group_id
		FROM character_registry.group_character_participations
		WHERE character_id = $1 AND simulation_mode = 'LIVE_PRIMARY' AND status = 'ACTIVE'
		LIMIT 1
	`, charID).Scan(&gid)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("query active LIVE_PRIMARY group: %w", mapPGError(err))
	}
	return &gid, nil
}

func loadFemaleRhSensitized(ctx context.Context, tx pgx.Tx, charID uuid.UUID) (bool, error) {
	var rh bool
	err := tx.QueryRow(ctx, `
		SELECT rh_sensitized
		FROM character_registry.character_female_reproductive_profiles
		WHERE character_id = $1
	`, charID).Scan(&rh)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("query female rh_sensitized: %w", mapPGError(err))
	}
	return rh, nil
}

func loadPregnancyByID(ctx context.Context, tx pgx.Tx, pregID uuid.UUID) (domain.PregnancyRecord, error) {
	var (
		p          domain.PregnancyRecord
		outcomeStr string
		lossPtr    *string
		causePtr   *string
	)
	err := tx.QueryRow(ctx, `
		SELECT id, child_character_id, mother_id, group_id, simulation_run_id,
		       gestation_cohort_id, outcome, loss_stage, gestational_age_days,
		       is_clinically_recognized, risk_band, primary_cause_category,
		       started_at_sim, resolved_at_sim, recovery_end_sim,
		       is_reappearance_pregnancy, service_version
		FROM character_registry.pregnancies
		WHERE id = $1
		FOR SHARE
	`, pregID).Scan(
		&p.ID, &p.ChildCharacterID, &p.MotherID, &p.GroupID, &p.SimulationRunID,
		&p.GestationCohortID, &outcomeStr, &lossPtr, &p.GestationalAgeDays,
		&p.IsClinicallyRecognized, &p.RiskBand, &causePtr,
		&p.StartedAtSim, &p.ResolvedAtSim, &p.RecoveryEndSim,
		&p.IsReappearancePregnancy, &p.ServiceVersion,
	)
	if err != nil {
		return domain.PregnancyRecord{}, mapPGError(err)
	}
	p.Outcome = domain.PregnancyOutcome(outcomeStr)
	if lossPtr != nil {
		p.LossStage = domain.PrenatalLossStage(*lossPtr)
	}
	if causePtr != nil {
		p.PrimaryCauseCategory = *causePtr
	}
	return p, nil
}

func (r *RegistryRepo) loadHistoryUpTo(ctx context.Context, tx pgx.Tx, charID uuid.UUID, cutoff time.Time) ([]domain.AttributeHistoryEntry, error) {
	rows, err := tx.Query(ctx, `
		SELECT id, character_id, source_group_id, pregnancy_id, effective_at_sim,
		       attribute_domain, attribute_key, previous_value_enc, new_value_enc,
		       change_source, is_reappearance_pregnancy_write, service_version, recorded_at
		FROM character_registry.character_attribute_history
		WHERE character_id = $1 AND effective_at_sim <= $2
		ORDER BY effective_at_sim ASC, recorded_at ASC, id ASC
	`, charID, cutoff)
	if err != nil {
		return nil, fmt.Errorf("query character_attribute_history: %w", mapPGError(err))
	}
	defer rows.Close()

	var out []domain.AttributeHistoryEntry
	for rows.Next() {
		var (
			e       domain.AttributeHistoryEntry
			domStr  string
			srcStr  string
			prevEnc []byte
			newEnc  []byte
		)
		if scanErr := rows.Scan(
			&e.ID, &e.CharacterID, &e.SourceGroupID, &e.PregnancyID, &e.EffectiveAtSim,
			&domStr, &e.AttributeKey, &prevEnc, &newEnc,
			&srcStr, &e.IsReappearancePregnancyWrite, &e.ServiceVersion, &e.RecordedAt,
		); scanErr != nil {
			return nil, scanErr
		}
		e.AttributeDomain = domain.AttributeDomain(domStr)
		e.ChangeSource = domain.HistoryChangeSource(srcStr)
		eff := e.EffectiveAtSim.UTC().Truncate(time.Microsecond)
		e.EffectiveAtSim = eff

		if len(prevEnc) > 0 {
			plainPrev, decErr := r.keyRing.Open(ctx, historyValueAAD("previous_value_enc", e.ID, e.CharacterID, e.AttributeKey, eff), prevEnc)
			if decErr != nil {
				return nil, fmt.Errorf("decrypt attribute history %s previous_value_enc: %w", e.ID, decErr)
			}
			e.PreviousValueJSON = plainPrev
		}
		plainNew, decErr := r.keyRing.Open(ctx, historyValueAAD("new_value_enc", e.ID, e.CharacterID, e.AttributeKey, eff), newEnc)
		if decErr != nil {
			return nil, fmt.Errorf("decrypt attribute history %s new_value_enc: %w", e.ID, decErr)
		}
		e.NewValueJSON = plainNew
		out = append(out, e)
	}
	return out, rows.Err()
}

func loadPregnanciesUpTo(ctx context.Context, tx pgx.Tx, motherID uuid.UUID, cutoff time.Time) ([]domain.PregnancyRecord, error) {
	return queryPregnancies(ctx, tx, `
		SELECT p.id, p.child_character_id, p.mother_id, sr.male_character_id, p.group_id,
		       p.simulation_run_id, p.gestation_cohort_id, p.outcome, p.loss_stage,
		       p.gestational_age_days, p.is_clinically_recognized, p.risk_band,
		       p.primary_cause_category, p.started_at_sim, p.resolved_at_sim,
		       p.recovery_end_sim, p.is_reappearance_pregnancy, p.service_version
		FROM character_registry.pregnancies p
		JOIN character_registry.simulation_runs sr ON sr.id = p.simulation_run_id
		WHERE p.mother_id = $1 AND p.started_at_sim <= $2
		ORDER BY p.started_at_sim ASC, p.id ASC
	`, motherID, cutoff)
}

func loadAllPregnancies(ctx context.Context, tx pgx.Tx, motherID uuid.UUID) ([]domain.PregnancyRecord, error) {
	return queryPregnancies(ctx, tx, `
		SELECT p.id, p.child_character_id, p.mother_id, sr.male_character_id, p.group_id,
		       p.simulation_run_id, p.gestation_cohort_id, p.outcome, p.loss_stage,
		       p.gestational_age_days, p.is_clinically_recognized, p.risk_band,
		       p.primary_cause_category, p.started_at_sim, p.resolved_at_sim,
		       p.recovery_end_sim, p.is_reappearance_pregnancy, p.service_version
		FROM character_registry.pregnancies p
		JOIN character_registry.simulation_runs sr ON sr.id = p.simulation_run_id
		WHERE p.mother_id = $1
		ORDER BY p.started_at_sim ASC, p.id ASC
	`, motherID)
}

func queryPregnancies(ctx context.Context, tx pgx.Tx, sqlQuery string, args ...any) ([]domain.PregnancyRecord, error) {
	rows, err := tx.Query(ctx, sqlQuery, args...)
	if err != nil {
		return nil, fmt.Errorf("query pregnancies: %w", mapPGError(err))
	}
	defer rows.Close()

	var out []domain.PregnancyRecord
	for rows.Next() {
		var (
			p          domain.PregnancyRecord
			outcomeStr string
			lossPtr    *string
			causePtr   *string
		)
		if scanErr := rows.Scan(
			&p.ID, &p.ChildCharacterID, &p.MotherID, &p.FatherID, &p.GroupID,
			&p.SimulationRunID, &p.GestationCohortID, &outcomeStr, &lossPtr,
			&p.GestationalAgeDays, &p.IsClinicallyRecognized, &p.RiskBand,
			&causePtr, &p.StartedAtSim, &p.ResolvedAtSim,
			&p.RecoveryEndSim, &p.IsReappearancePregnancy, &p.ServiceVersion,
		); scanErr != nil {
			return nil, scanErr
		}
		p.Outcome = domain.PregnancyOutcome(outcomeStr)
		if lossPtr != nil {
			p.LossStage = domain.PrenatalLossStage(*lossPtr)
		}
		if causePtr != nil {
			p.PrimaryCauseCategory = *causePtr
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func loadHealthProfile(ctx context.Context, tx pgx.Tx, charID uuid.UUID) (*domain.HealthProfile, error) {
	var hp domain.HealthProfile
	err := tx.QueryRow(ctx, `
		SELECT heart_health, waking_heart_rate_bpm, muscle_condition,
		       blood_pressure_systolic_mmhg, blood_pressure_diastolic_mmhg,
		       respiratory_health, vo2_max_ml_kg_min, metabolic_health,
		       immune_health, sleep_recovery_quality, stress_level, updated_at_sim
		FROM character_registry.character_health_profiles
		WHERE character_id = $1
	`, charID).Scan(
		&hp.HeartHealth, &hp.WakingHeartRateBPM, &hp.MuscleCondition,
		&hp.BloodPressureSystolicMMHg, &hp.BloodPressureDiastolicMMHg,
		&hp.RespiratoryHealth, &hp.VO2MaxMLKgMin, &hp.MetabolicHealth,
		&hp.ImmuneHealth, &hp.SleepRecoveryQuality, &hp.StressLevel, &hp.UpdatedAtSim,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("query character_health_profiles: %w", mapPGError(err))
	}
	return &hp, nil
}

func loadIntercourseProfile(ctx context.Context, tx pgx.Tx, charID uuid.UUID) (*domain.IntercourseProfile, error) {
	var ip domain.IntercourseProfile
	err := tx.QueryRow(ctx, `
		SELECT fertility_score, libido_score, intercourse_stamina,
		       desire_points_max, desire_points_current, desire_genetic_temperament,
		       last_desire_updated_at_sim, desire_curve_version, updated_at_sim
		FROM character_registry.character_intercourse_profiles
		WHERE character_id = $1
	`, charID).Scan(
		&ip.FertilityScore, &ip.LibidoScore, &ip.IntercourseStamina,
		&ip.DesirePointsMax, &ip.DesirePointsCurrent, &ip.DesireGeneticTemperament,
		&ip.LastDesireUpdatedAtSim, &ip.DesireCurveVersion, &ip.UpdatedAtSim,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("query character_intercourse_profiles: %w", mapPGError(err))
	}
	return &ip, nil
}

func loadFemaleProfile(ctx context.Context, tx pgx.Tx, charID uuid.UUID) (*domain.FemaleReproductiveProfile, error) {
	var (
		fr       domain.FemaleReproductiveProfile
		climStr  string
		mDate    *time.Time
		ovDate   *time.Time
		climDate *time.Time
	)
	err := tx.QueryRow(ctx, `
		SELECT rh_sensitized, date_of_first_menstruation, date_of_first_ovulation,
		       climacterium_state, climacterium_date, vaginismus, lubrication_quality, updated_at_sim
		FROM character_registry.character_female_reproductive_profiles
		WHERE character_id = $1
	`, charID).Scan(
		&fr.RhSensitized, &mDate, &ovDate,
		&climStr, &climDate, &fr.Vaginismus, &fr.LubricationQuality, &fr.UpdatedAtSim,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("query character_female_reproductive_profiles: %w", mapPGError(err))
	}
	fr.ClimacteriumState = domain.ClimacteriumState(climStr)
	if mDate != nil {
		d := domain.SimDateFromTimeUTC(*mDate)
		fr.DateOfFirstMenstruation = &d
	}
	if ovDate != nil {
		d := domain.SimDateFromTimeUTC(*ovDate)
		fr.DateOfFirstOvulation = &d
	}
	if climDate != nil {
		d := domain.SimDateFromTimeUTC(*climDate)
		fr.ClimacteriumDate = &d
	}
	return &fr, nil
}

func (r *RegistryRepo) loadMaleProfile(ctx context.Context, tx pgx.Tx, charID uuid.UUID) (*domain.MaleReproductiveProfile, error) {
	var (
		mr       domain.MaleReproductiveProfile
		fertDate *time.Time
		visEnc   []byte
	)
	err := tx.QueryRow(ctx, `
		SELECT date_of_first_fertility, erection_quality, ejaculation_quality,
		       refractory_period_minutes, desire_refractory_until_sim,
		       visual_preferences_enc, updated_at_sim
		FROM character_registry.character_male_reproductive_profiles
		WHERE character_id = $1
	`, charID).Scan(
		&fertDate, &mr.ErectionQuality, &mr.EjaculationQuality,
		&mr.RefractoryPeriodMinutes, &mr.DesireRefractoryUntilSim,
		&visEnc, &mr.UpdatedAtSim,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("query character_male_reproductive_profiles: %w", mapPGError(err))
	}
	if fertDate != nil {
		d := domain.SimDateFromTimeUTC(*fertDate)
		mr.DateOfFirstFertility = &d
	}
	if len(visEnc) > 0 {
		plain, decErr := r.keyRing.Open(ctx, crypto.ColumnAAD(schemaName, "character_male_reproductive_profiles", "visual_preferences_enc", charID.String()), visEnc)
		if decErr != nil {
			return nil, fmt.Errorf("decrypt visual_preferences_enc: %w", decErr)
		}
		var prefs struct {
			PreferredBreastSizeBand   string  `json:"preferred_breast_size_band"`
			BreastPreferenceTolerance float32 `json:"breast_preference_tolerance"`
			BreastVisualSalience      float32 `json:"breast_visual_salience"`
		}
		if unmErr := json.Unmarshal(plain, &prefs); unmErr == nil {
			mr.PreferredBreastSizeBand = domain.BreastSizeBand(prefs.PreferredBreastSizeBand)
			mr.BreastPreferenceTolerance = prefs.BreastPreferenceTolerance
			mr.BreastVisualSalience = prefs.BreastVisualSalience
		}
	}
	return &mr, nil
}

func (r *RegistryRepo) loadBreastProfile(ctx context.Context, tx pgx.Tx, charID uuid.UUID) (*domain.BreastProfile, error) {
	var (
		bp       domain.BreastProfile
		riskEnc  []byte
		bandStr  string
		stageStr string
		acheStr  string
	)
	err := tx.QueryRow(ctx, `
		SELECT breast_genetic_baseline, breast_tissue_elasticity_gene,
		       fibroglandular_density_gene, breast_cancer_genetic_risk_enc,
		       breast_volume_ml, breast_size_band, breast_age_appearance_stage,
		       breast_firmness_index, pregnancy_volume_delta_ml, breast_ache_severity,
		       breast_ache_score, mammary_curve_version, updated_at_sim
		FROM character_registry.character_breast_profiles
		WHERE character_id = $1
	`, charID).Scan(
		&bp.BreastGeneticBaseline, &bp.BreastTissueElasticityGene,
		&bp.FibroglandularDensityGene, &riskEnc,
		&bp.BreastVolumeML, &bandStr, &stageStr,
		&bp.BreastFirmnessIndex, &bp.PregnancyVolumeDeltaML, &acheStr,
		&bp.BreastAcheScore, &bp.MammaryCurveVersion, &bp.UpdatedAtSim,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("query character_breast_profiles: %w", mapPGError(err))
	}
	bp.BreastSizeBand = domain.BreastSizeBand(bandStr)
	bp.BreastAgeAppearanceStage = domain.BreastAgeAppearanceStage(stageStr)
	bp.BreastAcheSeverity = domain.BreastAcheSeverity(acheStr)
	plainRisk, decErr := r.keyRing.Open(ctx, crypto.ColumnAAD(schemaName, "character_breast_profiles", "breast_cancer_genetic_risk_enc", charID.String()), riskEnc)
	if decErr != nil {
		return nil, fmt.Errorf("decrypt breast_cancer_genetic_risk_enc: %w", decErr)
	}
	if v, pErr := strconv.ParseFloat(strings.TrimSpace(string(plainRisk)), 32); pErr == nil {
		bp.BreastCancerGeneticRisk = float32(v)
	}
	return &bp, nil
}

func loadCyclesUpTo(ctx context.Context, tx pgx.Tx, charID uuid.UUID, atDate domain.SimDate) ([]domain.MenstruationCycle, error) {
	return queryCycles(ctx, tx, `
		SELECT id, character_id, start_date, end_date, ovulation_date, ovulated_egg_cell_id, cycle_source
		FROM character_registry.menstruation_cycles
		WHERE character_id = $1 AND start_date <= $2
		ORDER BY start_date ASC
	`, charID, atDate.ToTimeUTC())
}

func loadAllCycles(ctx context.Context, tx pgx.Tx, charID uuid.UUID) ([]domain.MenstruationCycle, error) {
	return queryCycles(ctx, tx, `
		SELECT id, character_id, start_date, end_date, ovulation_date, ovulated_egg_cell_id, cycle_source
		FROM character_registry.menstruation_cycles
		WHERE character_id = $1
		ORDER BY start_date ASC
	`, charID)
}

func queryCycles(ctx context.Context, tx pgx.Tx, sqlQuery string, args ...any) ([]domain.MenstruationCycle, error) {
	rows, err := tx.Query(ctx, sqlQuery, args...)
	if err != nil {
		return nil, fmt.Errorf("query menstruation_cycles: %w", mapPGError(err))
	}
	defer rows.Close()

	var out []domain.MenstruationCycle
	for rows.Next() {
		var (
			c            domain.MenstruationCycle
			startT, endT time.Time
			ovT          *time.Time
		)
		if scanErr := rows.Scan(&c.ID, &c.CharacterID, &startT, &endT, &ovT, &c.OvulatedEggCellID, &c.CycleSource); scanErr != nil {
			return nil, scanErr
		}
		c.StartDate = domain.SimDateFromTimeUTC(startT)
		c.EndDate = domain.SimDateFromTimeUTC(endT)
		if ovT != nil {
			d := domain.SimDateFromTimeUTC(*ovT)
			c.OvulationDate = &d
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func loadDrugsUpTo(ctx context.Context, tx pgx.Tx, charID uuid.UUID, cutoff time.Time) ([]domain.MedicalDrugInterval, error) {
	rows, err := tx.Query(ctx, `
		SELECT drug_code, is_active, started_at_sim, stopped_at_sim
		FROM character_registry.character_medical_drugs
		WHERE character_id = $1 AND started_at_sim <= $2
		ORDER BY started_at_sim ASC
	`, charID, cutoff)
	if err != nil {
		return nil, fmt.Errorf("query character_medical_drugs: %w", mapPGError(err))
	}
	defer rows.Close()

	var out []domain.MedicalDrugInterval
	for rows.Next() {
		var d domain.MedicalDrugInterval
		var codeStr string
		if scanErr := rows.Scan(&codeStr, &d.IsActive, &d.StartedAtSim, &d.StoppedAtSim); scanErr != nil {
			return nil, scanErr
		}
		d.DrugCode = domain.MedicalDrugCode(codeStr)
		out = append(out, d)
	}
	return out, rows.Err()
}

func loadPartnerBondsUpTo(ctx context.Context, tx pgx.Tx, groupID, charID uuid.UUID, cutoff time.Time) ([]domain.PartnerBond, error) {
	rows, err := tx.Query(ctx, `
		SELECT id, group_id, character_a_id, character_b_id, bond_type, synchrony_score, established_at_sim, updated_at_sim
		FROM character_registry.partner_bonds
		WHERE group_id = $1 AND (character_a_id = $2 OR character_b_id = $2) AND established_at_sim <= $3
		ORDER BY established_at_sim ASC
	`, groupID, charID, cutoff)
	if err != nil {
		return nil, fmt.Errorf("query partner_bonds: %w", mapPGError(err))
	}
	defer rows.Close()

	var out []domain.PartnerBond
	for rows.Next() {
		var b domain.PartnerBond
		var typeStr string
		if scanErr := rows.Scan(&b.ID, &b.GroupID, &b.CharacterAID, &b.CharacterBID, &typeStr, &b.SynchronyScore, &b.EstablishedAtSim, &b.UpdatedAtSim); scanErr != nil {
			return nil, scanErr
		}
		b.BondType = domain.PartnerBondType(typeStr)
		out = append(out, b)
	}
	return out, rows.Err()
}

func loadGroupDesireCheckpoint(ctx context.Context, tx pgx.Tx, groupID, charID uuid.UUID) (*domain.GroupDesireCheckpoint, error) {
	var cp domain.GroupDesireCheckpoint
	err := tx.QueryRow(ctx, `
		SELECT group_id, character_id, desire_points_current, desire_refractory_until_sim,
		       last_desire_event_at_sim, consecutive_encounter_count
		FROM character_registry.group_desire_checkpoints
		WHERE group_id = $1 AND character_id = $2
	`, groupID, charID).Scan(
		&cp.GroupID, &cp.CharacterID, &cp.DesirePointsCurrent,
		&cp.DesireRefractoryUntilSim, &cp.LastDesireEventAtSim, &cp.ConsecutiveEncounterCount,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("query group_desire_checkpoints: %w", mapPGError(err))
	}
	return &cp, nil
}

func loadEjaculationsUpTo(ctx context.Context, tx pgx.Tx, fatherID uuid.UUID, cutoff time.Time) ([]time.Time, error) {
	rows, err := tx.Query(ctx, `
		SELECT occurred_at_sim
		FROM character_registry.ejaculation_records
		WHERE father_id = $1 AND occurred_at_sim <= $2
		ORDER BY occurred_at_sim DESC
		LIMIT 10
	`, fatherID, cutoff)
	if err != nil {
		return nil, fmt.Errorf("query ejaculation_records: %w", mapPGError(err))
	}
	defer rows.Close()

	var out []time.Time
	for rows.Next() {
		var t time.Time
		if scanErr := rows.Scan(&t); scanErr != nil {
			return nil, scanErr
		}
		out = append(out, t.UTC())
	}
	return out, rows.Err()
}

func (r *RegistryRepo) loadGenomeSummary(ctx context.Context, tx pgx.Tx, charID uuid.UUID) (*domain.GenomeSummary, error) {
	var (
		gs      domain.GenomeSummary
		riskEnc []byte
	)
	err := tx.QueryRow(ctx, `
		SELECT genome_schema_version, abo_alleles, rhd_alleles, genetic_risk_markers_enc
		FROM character_registry.character_genomes
		WHERE character_id = $1
	`, charID).Scan(&gs.GenomeSchemaVersion, &gs.ABOAlleles, &gs.RhDAlleles, &riskEnc)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("query character_genomes: %w", mapPGError(err))
	}
	plainRisk, decErr := r.keyRing.Open(ctx, crypto.ColumnAAD(schemaName, "character_genomes", "genetic_risk_markers_enc", charID.String()), riskEnc)
	if decErr != nil {
		return nil, fmt.Errorf("decrypt genetic_risk_markers_enc: %w", decErr)
	}
	var markers struct {
		PigmentationTraitDigest   string  `json:"pigmentation_trait_digest"`
		HeightPolygenicScore      float32 `json:"height_polygenic_score"`
		HasBreastCancerRiskMarker bool    `json:"has_breast_cancer_risk_marker"`
	}
	if unmErr := json.Unmarshal(plainRisk, &markers); unmErr == nil {
		gs.PigmentationTraitDigest = markers.PigmentationTraitDigest
		gs.HeightPolygenicScore = markers.HeightPolygenicScore
		gs.HasBreastCancerRiskMarker = markers.HasBreastCancerRiskMarker
	}
	return &gs, nil
}

func syncFrontierAfterAppend(
	ctx context.Context,
	tx pgx.Tx,
	identity domain.CharacterIdentity,
	p AppendHistoryParams,
	effectiveAt time.Time,
) error {
	if !p.IsReappearancePregnancyWrite && (identity.SimulatedUntilSim == nil || effectiveAt.After(identity.SimulatedUntilSim.UTC())) {
		if _, err := tx.Exec(ctx, `
			UPDATE character_registry.characters
			SET simulated_until_sim = $2, updated_at = now()
			WHERE id = $1
		`, p.CharacterID, effectiveAt); err != nil {
			return fmt.Errorf("advance characters.simulated_until_sim: %w", mapPGError(err))
		}
	}

	if p.AttributeKey == "rh_sensitized" {
		var b bool
		if json.Unmarshal(p.NewValueJSON, &b) == nil && b {
			if _, err := tx.Exec(ctx, `
				UPDATE character_registry.character_female_reproductive_profiles
				SET rh_sensitized = true, updated_at_sim = GREATEST(updated_at_sim, $2)
				WHERE character_id = $1
			`, p.CharacterID, effectiveAt); err != nil {
				return fmt.Errorf("sync monotonic rh_sensitized: %w", mapPGError(err))
			}
		}
	}

	if !p.IsReappearancePregnancyWrite && p.AttributeKey == "weight_kg" {
		var w float64
		if json.Unmarshal(p.NewValueJSON, &w) == nil && w > 0 {
			if _, err := tx.Exec(ctx, `
				UPDATE character_registry.characters
				SET weight_kg = $2, updated_at = now()
				WHERE id = $1
			`, p.CharacterID, float32(w)); err != nil {
				return fmt.Errorf("sync baseline characters.weight_kg: %w", mapPGError(err))
			}
		}
	}
	return nil
}

func historyValueAAD(column string, historyID, charID uuid.UUID, attrKey string, effectiveAt time.Time) crypto.AAD {
	return crypto.ScopedColumnAAD(
		schemaName,
		"character_attribute_history",
		column,
		historyID.String(),
		charID.String(),
		strings.TrimSpace(attrKey),
		effectiveAt.UTC().Format(aadTimeLayout),
	)
}
