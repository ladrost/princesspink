// SPDX-License-Identifier: BSD-3-Clause

package repository

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/ladrost/princesspink/libs/uuid"
	"github.com/ladrost/princesspink/services/character-registry/internal/domain"
	"github.com/ladrost/princesspink/services/character-registry/internal/refdata"
)

// ValidateFemaleWindowParams configures locked 6-gate validation inside a
// PostgreSQL transaction.
type ValidateFemaleWindowParams struct {
	MotherID                uuid.UUID
	GroupID                 *uuid.UUID
	CandidateConceptionSim  time.Time
	ProjectedBirthDate      domain.SimDate
	ProjectedRecoveryEndSim time.Time
	DesireCurveVersion      string
	MammaryCurveVersion     string
}

// ValidatePairParams configures canonically ordered SELECT ... FOR UPDATE pair
// validation inside a single PostgreSQL transaction.
type ValidatePairParams struct {
	Actor               domain.Actor
	Scope               domain.SimulationScope
	GroupID             *uuid.UUID
	MaleCharacterID     uuid.UUID
	FemaleCharacterID   uuid.UUID
	SimulatedAtSim      time.Time
	Protection          domain.EncounterProtection
	IsGMRoleplayEvent   bool
	DesireCurveVersion  string
	MammaryCurveVersion string
}

// DesirePairInputs returns loaded snapshots inputs for a character and optional
// partner inside one repeatable-read snapshot.
type DesirePairInputs struct {
	Character domain.StateReconstructionInput
	Partner   *domain.StateReconstructionInput
}

// LoadAndVerifyEraAlive loads character identity and LIVE_PRIMARY group state
// and evaluates Concept §2.7 / §2.8.4 era-liveness ownership rules.
func (r *RegistryRepo) LoadAndVerifyEraAlive(
	ctx context.Context,
	groupID, ownerUserID, charID uuid.UUID,
	refDate domain.SimDate,
) (domain.EligibilityVerdict, error) {
	if err := r.ensureReady(); err != nil {
		return domain.EligibilityVerdict{}, err
	}

	var verdict domain.EligibilityVerdict
	err := withTx(ctx, r.pool, pgx.RepeatableRead, func(txCtx context.Context, tx pgx.Tx) error {
		id, loadErr := r.loadCharacterIdentityTx(txCtx, tx, charID, false)
		if loadErr != nil {
			if errors.Is(loadErr, domain.ErrNotFound) {
				verdict = domain.EligibilityVerdict{DenialCode: "NOT_FOUND", DenialReason: "character not found"}
				return nil
			}
			return loadErr
		}
		activeLive, liveErr := loadActiveLiveGroupID(txCtx, tx, charID)
		if liveErr != nil {
			return liveErr
		}
		verdict = domain.VerifyEraAliveOwnedCharacter(domain.VerifyEraAliveInput{
			Identity:          id,
			GroupID:           groupID,
			OwnerUserID:       ownerUserID,
			ReferenceSimDate:  refDate,
			ActiveLiveGroupID: activeLive,
		})
		return nil
	})
	return verdict, err
}

// LoadAndVerifyUnownedNPC loads NPC identity, active LIVE_PRIMARY group,
// pending parental agreement, and optional claimant PC era-liveness state.
func (r *RegistryRepo) LoadAndVerifyUnownedNPC(
	ctx context.Context,
	groupID, charID uuid.UUID,
	refDate domain.SimDate,
	claimantUserID *uuid.UUID,
	allowSameGroupGMNPC bool,
	minPlayableAge int,
) (domain.EligibilityVerdict, error) {
	if err := r.ensureReady(); err != nil {
		return domain.EligibilityVerdict{}, err
	}

	var verdict domain.EligibilityVerdict
	err := withTx(ctx, r.pool, pgx.RepeatableRead, func(txCtx context.Context, tx pgx.Tx) error {
		id, loadErr := r.loadCharacterIdentityTx(txCtx, tx, charID, false)
		if loadErr != nil {
			if errors.Is(loadErr, domain.ErrNotFound) {
				verdict = domain.EligibilityVerdict{DenialCode: "NOT_FOUND", DenialReason: "character not found"}
				return nil
			}
			return loadErr
		}
		activeLive, liveErr := loadActiveLiveGroupID(txCtx, tx, charID)
		if liveErr != nil {
			return liveErr
		}
		hasPendingAgr, agrErr := hasPendingOwnershipAgreementTx(txCtx, tx, charID)
		if agrErr != nil {
			return agrErr
		}
		var claimantHasPC bool
		if claimantUserID != nil {
			claimantHasPC, agrErr = r.userHasEraAliveOwnedCharacterTx(txCtx, tx, *claimantUserID, groupID, refDate)
			if agrErr != nil {
				return agrErr
			}
		}
		verdict = domain.VerifyUnownedNpcEligible(domain.VerifyUnownedNpcInput{
			Identity:               id,
			GroupID:                groupID,
			ReferenceSimDate:       refDate,
			ClaimantUserID:         claimantUserID,
			AllowSameGroupGMNPC:    allowSameGroupGMNPC,
			ActiveLiveGroupID:      activeLive,
			HasPendingAgreement:    hasPendingAgr,
			ClaimantHasEraAlivePC:  claimantHasPC,
			ClaimantMinPlayableAge: minPlayableAge,
		})
		return nil
	})
	return verdict, err
}

// ListOwnedCharacters returns keyset-paginated characters owned by ownerUserID
// along with active non-archived Group seat mode and optional era-eligibility.
func (r *RegistryRepo) ListOwnedCharacters(
	ctx context.Context,
	ownerUserID uuid.UUID,
	refDate *domain.SimDate,
	targetGroupID *uuid.UUID,
	onlyEraEligible bool,
	cursor string,
	pageSize int,
) ([]domain.PlayerCharacterListItem, string, bool, error) {
	cursorUUID, normalizedSize, err := r.preparePagination(cursor, pageSize)
	if err != nil {
		return nil, "", false, err
	}
	pageSize = normalizedSize

	var (
		items      []domain.PlayerCharacterListItem
		nextCursor string
		hasMore    bool
	)

	err = withTx(ctx, r.pool, pgx.RepeatableRead, func(txCtx context.Context, tx pgx.Tx) error {
		fetchLimit := pageSize + 1
		if onlyEraEligible {
			// Scan bounded window when filtering in Go for era-liveness.
			fetchLimit = 100
		}

		rows, qErr := tx.Query(txCtx, `
			SELECT id
			FROM character_registry.characters
			WHERE owner_user_id = $1
			  AND ($2::uuid IS NULL OR id > $2)
			ORDER BY id ASC
			LIMIT $3
		`, ownerUserID, cursorUUID, fetchLimit)
		if qErr != nil {
			return fmt.Errorf("list owned characters: %w", mapPGError(qErr))
		}
		var ids []uuid.UUID
		for rows.Next() {
			var id uuid.UUID
			if scanErr := rows.Scan(&id); scanErr != nil {
				rows.Close()
				return scanErr
			}
			ids = append(ids, id)
		}
		rowsErr := rows.Err()
		rows.Close()
		if rowsErr != nil {
			return rowsErr
		}

		for idx, id := range ids {
			if !onlyEraEligible && len(items) == pageSize {
				hasMore = true
				break
			}
			identity, idErr := r.loadCharacterIdentityTx(txCtx, tx, id, false)
			if idErr != nil {
				return idErr
			}
			activeGroupID, activeMode, actErr := loadAnyActiveParticipationTx(txCtx, tx, id)
			if actErr != nil {
				return actErr
			}
			activeLiveID, liveErr := loadActiveLiveGroupID(txCtx, tx, id)
			if liveErr != nil {
				return liveErr
			}

			eraOK := false
			if refDate != nil {
				gID := uuid.UUID{}
				if targetGroupID != nil {
					gID = *targetGroupID
				}
				v := domain.VerifyEraAliveOwnedCharacter(domain.VerifyEraAliveInput{
					Identity:          identity,
					GroupID:           gID,
					OwnerUserID:       ownerUserID,
					ReferenceSimDate:  *refDate,
					ActiveLiveGroupID: activeLiveID,
				})
				eraOK = v.Eligible
			}
			if onlyEraEligible && !eraOK {
				continue
			}
			items = append(items, domain.PlayerCharacterListItem{
				Identity:              identity,
				EraEligible:           eraOK,
				ActiveGroupID:         activeGroupID,
				CurrentSimulationMode: activeMode,
			})
			if len(items) == pageSize {
				if idx < len(ids)-1 {
					hasMore = true
				}
				break
			}
		}
		if hasMore && len(items) > 0 {
			nextCursor = items[len(items)-1].Identity.ID.String()
		}
		return nil
	})
	return items, nextCursor, hasMore, err
}

// ValidateFemaleWindowLocked acquires a FOR UPDATE lock on mother_id, loads
// complete maternal state including future pregnancies and retained Egg-Reserve,
// and executes all six Concept §2.8.3 biological window gates atomically.
func (r *RegistryRepo) ValidateFemaleWindowLocked(
	ctx context.Context,
	p ValidateFemaleWindowParams,
) (domain.ValidateFemaleWindowResult, error) {
	if err := r.ensureReady(); err != nil {
		return domain.ValidateFemaleWindowResult{}, err
	}

	var res domain.ValidateFemaleWindowResult
	err := withTx(ctx, r.pool, pgx.ReadCommitted, func(txCtx context.Context, tx pgx.Tx) error {
		motherInput, loadErr := r.loadCharacterStateInputTx(txCtx, tx, LoadStateParams{
			CharacterID:         p.MotherID,
			AtSim:               p.CandidateConceptionSim,
			GroupID:             p.GroupID,
			DiscoveryMode:       domain.DiscoveryModeClinicalTransparent,
			DesireCurveVersion:  p.DesireCurveVersion,
			MammaryCurveVersion: p.MammaryCurveVersion,
		}, true, true)
		if loadErr != nil {
			return loadErr
		}
		eggRef, eggErr := loadEggReserveTx(txCtx, tx, p.MotherID)
		if eggErr != nil {
			return eggErr
		}
		motherSnap, recErr := domain.ReconstructStateAtSimTick(motherInput)
		if recErr != nil {
			if errors.Is(recErr, domain.ErrNotFound) {
				res = domain.ValidateFemaleWindowResult{
					DenialCode:   "FEMALE_NOT_ALIVE_AT_SIM",
					DenialReason: "mother is not alive at candidate conception timestamp",
				}
				return nil
			}
			return recErr
		}
		res = domain.ValidateFemaleBiologicalWindow(domain.ValidateFemaleWindowInput{
			MotherState:             motherSnap,
			ReconstructionInput:     motherInput,
			EggReserve:              eggRef,
			GroupID:                 p.GroupID,
			CandidateConceptionSim:  p.CandidateConceptionSim,
			ProjectedBirthDate:      p.ProjectedBirthDate,
			ProjectedRecoveryEndSim: p.ProjectedRecoveryEndSim,
		})
		return nil
	})
	return res, err
}

// ValidateSimulationPairLocked acquires row-level FOR UPDATE locks on strictly
// two characters in canonical lowercase UUIDv7 order (preventing deadlocks),
// loads all Group timelines and retained maternal Egg-Reserve, and evaluates
// Concept §2.10 Rules 1–4 + ADR-0020/ADR-0021 readiness.
func (r *RegistryRepo) ValidateSimulationPairLocked(
	ctx context.Context,
	p ValidatePairParams,
	ds *refdata.LoadedDatasets,
) (domain.ValidateSimulationPairResult, error) {
	if err := r.ensureReady(); err != nil {
		return domain.ValidateSimulationPairResult{}, err
	}

	var res domain.ValidateSimulationPairResult
	err := withTx(ctx, r.pool, pgx.ReadCommitted, func(txCtx context.Context, tx pgx.Tx) error {
		// Lock characters strictly in canonical ascending UUID order to guarantee
		// deadlock-freedom under concurrent overlapping simulation starts.
		firstID, secondID := p.MaleCharacterID, p.FemaleCharacterID
		if strings.Compare(p.FemaleCharacterID.String(), p.MaleCharacterID.String()) < 0 {
			firstID, secondID = p.FemaleCharacterID, p.MaleCharacterID
		}
		if _, lockErr := lockCharacterRowTx(txCtx, tx, firstID); lockErr != nil {
			return lockErr
		}
		if _, lockErr := lockCharacterRowTx(txCtx, tx, secondID); lockErr != nil {
			return lockErr
		}

		maleInput, mErr := r.loadCharacterStateInputTx(txCtx, tx, LoadStateParams{
			CharacterID:         p.MaleCharacterID,
			AtSim:               p.SimulatedAtSim,
			GroupID:             p.GroupID,
			DiscoveryMode:       domain.DiscoveryModeClinicalTransparent,
			DesireCurveVersion:  p.DesireCurveVersion,
			MammaryCurveVersion: p.MammaryCurveVersion,
		}, false, false)
		if mErr != nil {
			return mErr
		}

		femaleInput, fErr := r.loadCharacterStateInputTx(txCtx, tx, LoadStateParams{
			CharacterID:         p.FemaleCharacterID,
			AtSim:               p.SimulatedAtSim,
			GroupID:             p.GroupID,
			DiscoveryMode:       domain.DiscoveryModeClinicalTransparent,
			DesireCurveVersion:  p.DesireCurveVersion,
			MammaryCurveVersion: p.MammaryCurveVersion,
		}, false, true)
		if fErr != nil {
			return fErr
		}

		maleParts, mpErr := loadGroupParticipationsTx(txCtx, tx, p.MaleCharacterID)
		if mpErr != nil {
			return mpErr
		}
		femaleParts, fpErr := loadGroupParticipationsTx(txCtx, tx, p.FemaleCharacterID)
		if fpErr != nil {
			return fpErr
		}
		eggRef, eggErr := loadEggReserveTx(txCtx, tx, p.FemaleCharacterID)
		if eggErr != nil {
			return eggErr
		}

		res = domain.ValidateSimulationPairAndTimelines(domain.ValidateSimulationPairInput{
			Actor:                p.Actor,
			Scope:                p.Scope,
			GroupID:              p.GroupID,
			SimulatedAtSim:       p.SimulatedAtSim,
			Protection:           p.Protection,
			IsGMRoleplayEvent:    p.IsGMRoleplayEvent,
			MaleInput:            maleInput,
			FemaleInput:          femaleInput,
			MaleParticipations:   maleParts,
			FemaleParticipations: femaleParts,
			FemaleEggReserve:     eggRef,
		}, ds)
		return nil
	})
	return res, err
}

// LoadDesireEvaluationPair loads state reconstruction inputs for characterID
// and optional partnerID inside one repeatable-read snapshot.
func (r *RegistryRepo) LoadDesireEvaluationPair(
	ctx context.Context,
	p LoadStateParams,
	partnerID *uuid.UUID,
) (DesirePairInputs, error) {
	if err := r.ensureReady(); err != nil {
		return DesirePairInputs{}, err
	}

	var out DesirePairInputs
	err := withTx(ctx, r.pool, pgx.RepeatableRead, func(txCtx context.Context, tx pgx.Tx) error {
		charIn, cErr := r.loadCharacterStateInputTx(txCtx, tx, p, false, false)
		if cErr != nil {
			return cErr
		}
		out.Character = charIn
		if partnerID != nil && !partnerID.IsNil() {
			partParams := p
			partParams.CharacterID = *partnerID
			partIn, pErr := r.loadCharacterStateInputTx(txCtx, tx, partParams, false, false)
			if pErr != nil {
				return pErr
			}
			out.Partner = &partIn
		}
		return nil
	})
	return out, err
}

func (r *RegistryRepo) preparePagination(cursor string, pageSize int) (*uuid.UUID, int, error) {
	if err := r.ensureReady(); err != nil {
		return nil, 0, err
	}
	if pageSize <= 0 || pageSize > 100 {
		pageSize = 25
	}
	if strings.TrimSpace(cursor) == "" {
		return nil, pageSize, nil
	}
	parsed, err := uuid.Parse(strings.TrimSpace(cursor))
	if err != nil {
		return nil, 0, fmt.Errorf("%w: invalid pagination cursor", domain.ErrInvalidArgument)
	}
	return &parsed, pageSize, nil
}

func (r *RegistryRepo) ensureReady() error {
	if r == nil || r.pool == nil || r.keyRing == nil {
		return fmt.Errorf("%w: registry repository is not initialized", domain.ErrFailedPrecondition)
	}
	return nil
}

func lockCharacterRowTx(ctx context.Context, tx pgx.Tx, charID uuid.UUID) (uuid.UUID, error) {
	var locked uuid.UUID
	err := tx.QueryRow(ctx, `
		SELECT id
		FROM character_registry.characters
		WHERE id = $1
		FOR UPDATE
	`, charID).Scan(&locked)
	if err != nil {
		return uuid.UUID{}, mapPGError(err)
	}
	return locked, nil
}

func loadGroupParticipationsTx(ctx context.Context, tx pgx.Tx, charID uuid.UUID) ([]domain.GroupParticipation, error) {
	rows, err := tx.Query(ctx, `
		SELECT id, group_id, character_id, participation_role, simulation_mode,
		       COALESCE(activated_by_user_id, '00000000-0000-0000-0000-000000000000'::uuid),
		       entry_sim_date, exit_sim_date, status, created_at
		FROM character_registry.group_character_participations
		WHERE character_id = $1
		ORDER BY entry_sim_date ASC, id ASC
	`, charID)
	if err != nil {
		return nil, fmt.Errorf("query group_character_participations: %w", mapPGError(err))
	}
	defer rows.Close()

	var out []domain.GroupParticipation
	for rows.Next() {
		var (
			gp      domain.GroupParticipation
			roleStr string
			modeStr string
			statStr string
		)
		if scanErr := rows.Scan(
			&gp.ID, &gp.GroupID, &gp.CharacterID, &roleStr, &modeStr,
			&gp.ActivatedByUserID, &gp.EntrySimDate, &gp.ExitSimDate, &statStr, &gp.CreatedAt,
		); scanErr != nil {
			return nil, scanErr
		}
		gp.ParticipationRole = domain.ParticipationRole(roleStr)
		gp.SimulationMode = domain.SimulationMode(modeStr)
		gp.Status = domain.ParticipationStatus(statStr)
		out = append(out, gp)
	}
	return out, rows.Err()
}

func loadAnyActiveParticipationTx(ctx context.Context, tx pgx.Tx, charID uuid.UUID) (*uuid.UUID, domain.SimulationMode, error) {
	var (
		gid     uuid.UUID
		modeStr string
	)
	err := tx.QueryRow(ctx, `
		SELECT group_id, simulation_mode
		FROM character_registry.group_character_participations
		WHERE character_id = $1 AND status = 'ACTIVE'
		ORDER BY CASE WHEN simulation_mode = 'LIVE_PRIMARY' THEN 0 ELSE 1 END ASC, created_at DESC
		LIMIT 1
	`, charID).Scan(&gid, &modeStr)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, "", nil
	}
	if err != nil {
		return nil, "", fmt.Errorf("query active participation: %w", mapPGError(err))
	}
	return &gid, domain.SimulationMode(modeStr), nil
}

func loadEggReserveTx(ctx context.Context, tx pgx.Tx, charID uuid.UUID) (*domain.EggReserveRef, error) {
	var er domain.EggReserveRef
	err := tx.QueryRow(ctx, `
		SELECT character_id, initial_egg_count, remaining_egg_count,
		       sqlite_artifact_uri, artifact_dek_wrapped, archive_tier
		FROM character_registry.character_egg_reserves
		WHERE character_id = $1
	`, charID).Scan(
		&er.CharacterID, &er.InitialEggCount, &er.RemainingEggCount,
		&er.SQLiteArtifactURI, &er.ArtifactDEKWrapped, &er.ArchiveTier,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("query character_egg_reserves: %w", mapPGError(err))
	}
	return &er, nil
}

func hasPendingOwnershipAgreementTx(ctx context.Context, tx pgx.Tx, charID uuid.UUID) (bool, error) {
	var exists bool
	err := tx.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1
			FROM character_registry.ownership_agreements
			WHERE character_id = $1 AND status = 'PENDING'
		)
	`, charID).Scan(&exists)
	if err != nil {
		return false, fmt.Errorf("check pending ownership_agreements: %w", mapPGError(err))
	}
	return exists, nil
}

func (r *RegistryRepo) userHasEraAliveOwnedCharacterTx(
	ctx context.Context,
	tx pgx.Tx,
	userID, targetGroupID uuid.UUID,
	refDate domain.SimDate,
) (bool, error) {
	rows, err := tx.Query(ctx, `
		SELECT id
		FROM character_registry.characters
		WHERE owner_user_id = $1
	`, userID)
	if err != nil {
		return false, fmt.Errorf("query user owned characters: %w", mapPGError(err))
	}
	var ids []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		if scanErr := rows.Scan(&id); scanErr != nil {
			rows.Close()
			return false, scanErr
		}
		ids = append(ids, id)
	}
	rowsErr := rows.Err()
	rows.Close()
	if rowsErr != nil {
		return false, rowsErr
	}

	for _, id := range ids {
		identity, idErr := r.loadCharacterIdentityTx(ctx, tx, id, false)
		if idErr != nil {
			return false, idErr
		}
		activeLive, liveErr := loadActiveLiveGroupID(ctx, tx, id)
		if liveErr != nil {
			return false, liveErr
		}
		v := domain.VerifyEraAliveOwnedCharacter(domain.VerifyEraAliveInput{
			Identity:          identity,
			GroupID:           targetGroupID,
			OwnerUserID:       userID,
			ReferenceSimDate:  refDate,
			ActiveLiveGroupID: activeLive,
		})
		if v.Eligible {
			return true, nil
		}
	}
	return false, nil
}
