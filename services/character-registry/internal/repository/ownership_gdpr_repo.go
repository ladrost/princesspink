// SPDX-License-Identifier: BSD-3-Clause

package repository

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/ladrost/princesspink/libs/crypto"
	"github.com/ladrost/princesspink/libs/uuid"
	"github.com/ladrost/princesspink/services/character-registry/internal/domain"
)

const userDataExportSchemaVersion = "princesspink.character-registry.export.v1"

// ClaimNPCParams configures an atomic NPC_OWNERSHIP_CLAIM transaction.
type ClaimNPCParams struct {
	ClaimantUserID      uuid.UUID
	TargetGroupID       uuid.UUID
	CharacterID         uuid.UUID
	ReferenceSimDate    domain.SimDate
	AllowSameGroupGMNPC bool
	RequiresGMApproval  bool
	ApprovedByGMID      *uuid.UUID
	Policy              domain.NPCOwnershipClaimConfig
	Now                 time.Time
	ClaimEventBuilder   func(claimID, charID, claimantID, targetGroupID uuid.UUID, replayImmutable bool, claimedAt time.Time) (*domain.OutboxEvent, error)
}

// ClaimNPCResult returns the updated CharacterIdentity and claim disposition.
type ClaimNPCResult struct {
	Character       domain.CharacterIdentity
	ClaimStatus     string
	ReplayImmutable bool
}

// ResolveAgreementParams configures parental OWNERSHIP_AGREEMENT resolution.
type ResolveAgreementParams struct {
	Actor               domain.Actor
	AgreementID         uuid.UUID
	Accept              bool
	ProposedOwnerUserID *uuid.UUID
	Now                 time.Time
	AgreedEventBuilder  func(agreementID, charID, ownerUserID uuid.UUID, originGroupID *uuid.UUID, agreedAt time.Time) (*domain.OutboxEvent, error)
}

// ResolveAgreementResult returns the updated OwnershipAgreement and child identity.
type ResolveAgreementResult struct {
	Agreement domain.OwnershipAgreement
	Child     domain.CharacterIdentity
}

// CancelledTransferRef carries identifiers of pending transfers canceled by
// GDPR Art. 17 erasure so callers can enqueue CharacterTransferCancelledEvent.
type CancelledTransferRef struct {
	TransferID  uuid.UUID
	CharacterID uuid.UUID
	GroupID     *uuid.UUID
}

// ClaimUnownedNPC executes an atomic NPC_OWNERSHIP_CLAIM under FOR UPDATE
// character locking plus PostgreSQL 19 `UPDATE ... WHERE owner_user_id IS NULL
// RETURNING OLD, NEW` so concurrent claims cleanly reject conflicts.
func (r *RegistryRepo) ClaimUnownedNPC(ctx context.Context, p ClaimNPCParams) (ClaimNPCResult, error) {
	if err := r.ensureReady(); err != nil {
		return ClaimNPCResult{}, err
	}

	var out ClaimNPCResult
	err := withTx(ctx, r.pool, pgx.ReadCommitted, func(txCtx context.Context, tx pgx.Tx) error {
		identity, err := r.loadCharacterIdentityTx(txCtx, tx, p.CharacterID, true)
		if err != nil {
			return err
		}
		if identity.OwnerUserID != nil {
			return fmt.Errorf("%w: target character is already owned", domain.ErrConflict)
		}

		activeLive, err := loadActiveLiveGroupID(txCtx, tx, p.CharacterID)
		if err != nil {
			return err
		}
		hasPendingAgr, err := hasPendingOwnershipAgreementTx(txCtx, tx, p.CharacterID)
		if err != nil {
			return err
		}
		claimantHasPC, err := r.userHasEraAliveOwnedCharacterTx(txCtx, tx, p.ClaimantUserID, p.TargetGroupID, p.ReferenceSimDate)
		if err != nil {
			return err
		}

		allowSameGM := p.AllowSameGroupGMNPC || p.Policy.AllowSameGroupGMNPC
		verdict := domain.VerifyUnownedNpcEligible(domain.VerifyUnownedNpcInput{
			Identity:               identity,
			GroupID:                p.TargetGroupID,
			ReferenceSimDate:       p.ReferenceSimDate,
			ClaimantUserID:         &p.ClaimantUserID,
			AllowSameGroupGMNPC:    allowSameGM,
			ActiveLiveGroupID:      activeLive,
			HasPendingAgreement:    hasPendingAgr,
			ClaimantHasEraAlivePC:  claimantHasPC,
			ClaimantMinPlayableAge: p.Policy.MinPlayableAgeYears,
		})
		if !verdict.Eligible {
			if verdict.DenialCode == "CHARACTER_IS_OWNED" {
				return fmt.Errorf("%w: %s", domain.ErrConflict, verdict.DenialReason)
			}
			return fmt.Errorf("%w: %s (%s)", domain.ErrFailedPrecondition, verdict.DenialReason, verdict.DenialCode)
		}

		if p.Policy.MaxPlayableAgeYears > 0 && identity.DateOfBirth != nil {
			age := identity.DateOfBirth.AgeYearsAt(p.ReferenceSimDate)
			if age > p.Policy.MaxPlayableAgeYears {
				return fmt.Errorf("%w: NPC age %d exceeds max_playable_age_years %d", domain.ErrFailedPrecondition, age, p.Policy.MaxPlayableAgeYears)
			}
		}
		if len(p.Policy.AllowedCreationSources) > 0 && !slices.Contains(p.Policy.AllowedCreationSources, identity.CreationSource) {
			return fmt.Errorf("%w: creation_source %s is not permitted for NPC_OWNERSHIP_CLAIM in this group", domain.ErrFailedPrecondition, identity.CreationSource)
		}

		prevSource := string(identity.CreationSource)
		if prevSource != string(domain.CreationSourceSystemSeed) &&
			prevSource != string(domain.CreationSourceGMNPC) &&
			prevSource != string(domain.CreationSourceConception) {
			return fmt.Errorf("%w: creation_source %s cannot be claimed as an unowned NPC", domain.ErrFailedPrecondition, prevSource)
		}

		// Require GM sign-off without mutating owner_user_id when policy demands approval and no GM approval UUID was provided.
		if p.RequiresGMApproval && p.ApprovedByGMID == nil {
			claimID, idErr := uuid.NewV7()
			if idErr != nil {
				return idErr
			}
			var existingPending uuid.UUID
			chkErr := tx.QueryRow(txCtx, `
				SELECT id
				FROM character_registry.npc_ownership_claims
				WHERE character_id = $1 AND claiming_user_id = $2 AND target_group_id = $3 AND status = 'PENDING_GM_APPROVAL'
				LIMIT 1
			`, p.CharacterID, p.ClaimantUserID, p.TargetGroupID).Scan(&existingPending)
			if chkErr == nil {
				out = ClaimNPCResult{
					Character:       identity,
					ClaimStatus:     "PENDING_GM_APPROVAL",
					ReplayImmutable: verdict.ReplayImmutable,
				}
				return nil
			} else if !errors.Is(chkErr, pgx.ErrNoRows) {
				return fmt.Errorf("check existing pending claim: %w", mapPGError(chkErr))
			}

			if _, insErr := tx.Exec(txCtx, `
				INSERT INTO character_registry.npc_ownership_claims (
					id, character_id, claiming_user_id, target_group_id,
					reference_sim_date, previous_creation_source, status, claimed_at
				)
				VALUES ($1, $2, $3, $4, $5, $6, 'PENDING_GM_APPROVAL', $7)
			`, claimID, p.CharacterID, p.ClaimantUserID, p.TargetGroupID,
				p.ReferenceSimDate.ToTimeUTC(), prevSource, p.Now.UTC()); insErr != nil {
				return fmt.Errorf("insert pending npc_ownership_claims: %w", mapPGError(insErr))
			}
			out = ClaimNPCResult{
				Character:       identity,
				ClaimStatus:     "PENDING_GM_APPROVAL",
				ReplayImmutable: verdict.ReplayImmutable,
			}
			return nil
		}

		// Atomic conditional takeover using PostgreSQL 19 RETURNING OLD, NEW.
		var (
			oldOwner *uuid.UUID
			newOwner *uuid.UUID
		)
		updErr := tx.QueryRow(txCtx, `
			UPDATE character_registry.characters
			SET owner_user_id = $2, updated_at = now()
			WHERE id = $1 AND owner_user_id IS NULL
			RETURNING OLD.owner_user_id, NEW.owner_user_id
		`, p.CharacterID, p.ClaimantUserID).Scan(&oldOwner, &newOwner)
		if updErr != nil {
			if errors.Is(updErr, pgx.ErrNoRows) {
				return fmt.Errorf("%w: target character ownership was claimed concurrently", domain.ErrConflict)
			}
			return fmt.Errorf("atomic NPC ownership claim update: %w", mapPGError(updErr))
		}
		if oldOwner != nil || newOwner == nil || *newOwner != p.ClaimantUserID {
			return fmt.Errorf("%w: unexpected RETURNING OLD, NEW ownership state", domain.ErrConflict)
		}

		// Finalize any earlier PENDING_GM_APPROVAL row or insert fresh CLAIMED audit record.
		var claimID uuid.UUID
		updClaimErr := tx.QueryRow(txCtx, `
			UPDATE character_registry.npc_ownership_claims
			SET status = 'CLAIMED', approved_by_gm_id = $4, claimed_at = $5
			WHERE id = (
				SELECT id
				FROM character_registry.npc_ownership_claims
				WHERE character_id = $1 AND claiming_user_id = $2 AND target_group_id = $3
				  AND status = 'PENDING_GM_APPROVAL'
				ORDER BY claimed_at DESC
				LIMIT 1
			)
			RETURNING id
		`, p.CharacterID, p.ClaimantUserID, p.TargetGroupID, p.ApprovedByGMID, p.Now.UTC()).Scan(&claimID)
		if updClaimErr != nil {
			if !errors.Is(updClaimErr, pgx.ErrNoRows) {
				return fmt.Errorf("finalize pending npc_ownership_claims: %w", mapPGError(updClaimErr))
			}
			var idErr error
			claimID, idErr = uuid.NewV7()
			if idErr != nil {
				return idErr
			}
			if _, insErr := tx.Exec(txCtx, `
				INSERT INTO character_registry.npc_ownership_claims (
					id, character_id, claiming_user_id, target_group_id,
					reference_sim_date, previous_creation_source, approved_by_gm_id, status, claimed_at
				)
				VALUES ($1, $2, $3, $4, $5, $6, $7, 'CLAIMED', $8)
			`, claimID, p.CharacterID, p.ClaimantUserID, p.TargetGroupID,
				p.ReferenceSimDate.ToTimeUTC(), prevSource, p.ApprovedByGMID, p.Now.UTC()); insErr != nil {
				return fmt.Errorf("insert claimed npc_ownership_claims: %w", mapPGError(insErr))
			}
		}

		// Close any competing pending claims on the same character.
		if _, rejErr := tx.Exec(txCtx, `
			UPDATE character_registry.npc_ownership_claims
			SET status = 'REJECTED'
			WHERE character_id = $1 AND status = 'PENDING_GM_APPROVAL'
		`, p.CharacterID); rejErr != nil {
			return fmt.Errorf("reject competing pending claims: %w", mapPGError(rejErr))
		}

		if p.ClaimEventBuilder != nil {
			evt, evtErr := p.ClaimEventBuilder(claimID, p.CharacterID, p.ClaimantUserID, p.TargetGroupID, verdict.ReplayImmutable, p.Now.UTC())
			if evtErr != nil {
				return evtErr
			}
			if evt != nil {
				if _, enqErr := r.outbox.enqueue(txCtx, tx, *evt); enqErr != nil {
					return enqErr
				}
			}
		}

		updatedOwner := p.ClaimantUserID
		identity.OwnerUserID = &updatedOwner
		out = ClaimNPCResult{
			Character:       identity,
			ClaimStatus:     "CLAIMED",
			ReplayImmutable: verdict.ReplayImmutable,
		}
		return nil
	})
	return out, err
}

// ResolveOwnershipAgreement records a parent Player's consent or contest on a
// PENDING child OWNERSHIP_AGREEMENT under FOR UPDATE locks, handling both mutual
// PC-PC consent and sole PC + unowned NPC co-parent resolution.
func (r *RegistryRepo) ResolveOwnershipAgreement(ctx context.Context, p ResolveAgreementParams) (ResolveAgreementResult, error) {
	if err := r.ensureReady(); err != nil {
		return ResolveAgreementResult{}, err
	}

	var out ResolveAgreementResult
	now := p.Now.UTC()

	err := withTx(ctx, r.pool, pgx.ReadCommitted, func(txCtx context.Context, tx pgx.Tx) error {
		agr, err := loadAgreementByIDTx(txCtx, tx, p.AgreementID, true)
		if err != nil {
			return err
		}
		child, err := r.loadCharacterIdentityTx(txCtx, tx, agr.ChildCharacterID, true)
		if err != nil {
			return err
		}
		if err := attachParents(txCtx, tx, &child); err != nil {
			return err
		}

		if agr.Status != domain.AgreementStatusPending {
			return fmt.Errorf("%w: ownership agreement %s is already %s", domain.ErrFailedPrecondition, p.AgreementID, agr.Status)
		}

		isMotherParent := agr.MotherOwnerUserID != nil && *agr.MotherOwnerUserID == p.Actor.UserID
		isFatherParent := agr.FatherOwnerUserID != nil && *agr.FatherOwnerUserID == p.Actor.UserID
		if !isMotherParent && !isFatherParent {
			return fmt.Errorf("%w: only biological parent owning Players may resolve this custody agreement", domain.ErrPermissionDenied)
		}

		// Auto-close as CLOSED_PRENATAL_LOSS when child ended in natural prenatal loss.
		if child.LifecycleState == domain.LifecycleDeceased && child.DateOfBirth == nil {
			if _, closeErr := tx.Exec(txCtx, `
				UPDATE character_registry.ownership_agreements
				SET status = 'CLOSED_PRENATAL_LOSS', agreed_at = $2
				WHERE id = $1
			`, agr.ID, now); closeErr != nil {
				return fmt.Errorf("close prenatal-loss ownership agreement: %w", mapPGError(closeErr))
			}
			return fmt.Errorf("%w: ownership agreement closed due to natural prenatal loss", domain.ErrFailedPrecondition)
		}

		if !p.Accept {
			if _, rejErr := tx.Exec(txCtx, `
				UPDATE character_registry.ownership_agreements
				SET status = 'REJECTED', agreed_at = $2
				WHERE id = $1
			`, agr.ID, now); rejErr != nil {
				return fmt.Errorf("contest ownership agreement: %w", mapPGError(rejErr))
			}
			agr.Status = domain.AgreementStatusContested
			agr.ResolvedAt = &now
			out = ResolveAgreementResult{Agreement: agr, Child: child}
			return nil
		}

		proposedOwner := agr.ProposedOwnerUserID
		resetOther := false
		if p.ProposedOwnerUserID != nil && !p.ProposedOwnerUserID.IsNil() {
			validMother := agr.MotherOwnerUserID != nil && *agr.MotherOwnerUserID == *p.ProposedOwnerUserID
			validFather := agr.FatherOwnerUserID != nil && *agr.FatherOwnerUserID == *p.ProposedOwnerUserID
			if !validMother && !validFather {
				return fmt.Errorf("%w: proposed_owner_user_id must belong to one of the child's biological parent owners", domain.ErrInvalidArgument)
			}
			if proposedOwner == nil || *proposedOwner != *p.ProposedOwnerUserID {
				copyOwner := *p.ProposedOwnerUserID
				proposedOwner = &copyOwner
				resetOther = true
			}
		}
		if proposedOwner == nil {
			return fmt.Errorf("%w: proposed_owner_user_id is required", domain.ErrInvalidArgument)
		}

		motherAcc := agr.MotherOwnerAccepted
		fatherAcc := agr.FatherOwnerAccepted
		if resetOther {
			motherAcc = false
			fatherAcc = false
		}
		if isMotherParent {
			motherAcc = true
		}
		if isFatherParent {
			fatherAcc = true
		}

		// Complete when all existing PC parents accepted (both for 2-PC pairs, or sole PC when co-parent is an unowned NPC).
		allRequiredAccepted := (agr.MotherOwnerUserID == nil || motherAcc) &&
			(agr.FatherOwnerUserID == nil || fatherAcc)

		var motherTS, fatherTS *time.Time
		if motherAcc {
			motherTS = &now
		}
		if fatherAcc {
			fatherTS = &now
		}

		if !allRequiredAccepted {
			if _, updErr := tx.Exec(txCtx, `
				UPDATE character_registry.ownership_agreements
				SET proposed_owner_user_id = $2,
				    mother_accepted_at = $3,
				    father_accepted_at = $4
				WHERE id = $1
			`, agr.ID, *proposedOwner, motherTS, fatherTS); updErr != nil {
				return fmt.Errorf("record partial ownership consent: %w", mapPGError(updErr))
			}
			agr.ProposedOwnerUserID = proposedOwner
			agr.MotherOwnerAccepted = motherAcc
			agr.FatherOwnerAccepted = fatherAcc
			out = ResolveAgreementResult{Agreement: agr, Child: child}
			return nil
		}

		var oldOwner, newOwner *uuid.UUID
		if childUpdErr := tx.QueryRow(txCtx, `
			UPDATE character_registry.characters
			SET owner_user_id = $2, updated_at = now()
			WHERE id = $1 AND owner_user_id IS NULL
			RETURNING OLD.owner_user_id, NEW.owner_user_id
		`, child.ID, *proposedOwner).Scan(&oldOwner, &newOwner); childUpdErr != nil {
			if errors.Is(childUpdErr, pgx.ErrNoRows) {
				return fmt.Errorf("%w: child character is already owned", domain.ErrConflict)
			}
			return fmt.Errorf("assign agreed child owner: %w", mapPGError(childUpdErr))
		}

		if _, agrUpdErr := tx.Exec(txCtx, `
			UPDATE character_registry.ownership_agreements
			SET proposed_owner_user_id = $2,
			    mother_accepted_at = $3,
			    father_accepted_at = $4,
			    status = 'AGREED',
			    agreed_at = $5
			WHERE id = $1
		`, agr.ID, *proposedOwner, motherTS, fatherTS, now); agrUpdErr != nil {
			return fmt.Errorf("finalize agreed ownership agreement: %w", mapPGError(agrUpdErr))
		}

		if p.AgreedEventBuilder != nil {
			evt, evtErr := p.AgreedEventBuilder(agr.ID, child.ID, *proposedOwner, child.OriginGroupID, now)
			if evtErr != nil {
				return evtErr
			}
			if evt != nil {
				if _, enqErr := r.outbox.enqueue(txCtx, tx, *evt); enqErr != nil {
					return enqErr
				}
			}
		}

		child.OwnerUserID = proposedOwner
		agr.ProposedOwnerUserID = proposedOwner
		agr.MotherOwnerAccepted = motherAcc
		agr.FatherOwnerAccepted = fatherAcc
		agr.Status = domain.AgreementStatusAgreed
		agr.ResolvedAt = &now
		out = ResolveAgreementResult{Agreement: agr, Child: child}
		return nil
	})
	return out, err
}

// ListOwnershipAgreements lists cursor-paginated parental custody agreements
// involving userID with optional status filter.
func (r *RegistryRepo) ListOwnershipAgreements(
	ctx context.Context,
	userID uuid.UUID,
	statusFilter *domain.OwnershipAgreementStatus,
	cursor string,
	pageSize int,
) ([]domain.OwnershipAgreement, string, bool, error) {
	cursorUUID, normalizedSize, err := r.preparePagination(cursor, pageSize)
	if err != nil {
		return nil, "", false, err
	}
	pageSize = normalizedSize

	var dbStatusPtr *string
	if statusFilter != nil && statusFilter.Valid() {
		s := agreementStatusToDB(*statusFilter)
		dbStatusPtr = &s
	}

	var (
		items      []domain.OwnershipAgreement
		nextCursor string
		hasMore    bool
	)
	err = withTx(ctx, r.pool, pgx.RepeatableRead, func(txCtx context.Context, tx pgx.Tx) error {
		rows, qErr := tx.Query(txCtx, `
			SELECT oa.id, oa.character_id, c.origin_group_id,
			       oa.mother_player_id, oa.father_player_id, oa.proposed_owner_user_id,
			       oa.status, oa.mother_accepted_at, oa.father_accepted_at,
			       oa.created_at, oa.agreed_at
			FROM character_registry.ownership_agreements oa
			JOIN character_registry.characters c ON c.id = oa.character_id
			WHERE (oa.mother_player_id = $1 OR oa.father_player_id = $1 OR oa.proposed_owner_user_id = $1)
			  AND ($2::text IS NULL OR oa.status = $2)
			  AND ($3::uuid IS NULL OR oa.id > $3)
			ORDER BY oa.id ASC
			LIMIT $4
		`, userID, dbStatusPtr, cursorUUID, pageSize+1)
		if qErr != nil {
			return fmt.Errorf("list ownership_agreements: %w", mapPGError(qErr))
		}
		defer rows.Close()

		for rows.Next() {
			if len(items) == pageSize {
				hasMore = true
				break
			}
			agr, scanErr := scanAgreementRow(rows)
			if scanErr != nil {
				return scanErr
			}
			items = append(items, agr)
		}
		if rErr := rows.Err(); rErr != nil {
			return rErr
		}
		if hasMore && len(items) > 0 {
			nextCursor = items[len(items)-1].ID.String()
		}
		return nil
	})
	return items, nextCursor, hasMore, err
}

// CollectUserDataExport produces the GDPR Art. 15/20 machine-readable JSON
// export strictly limited to userID's own records without leaking third-party
// user identities, counterparty notes, or raw genome/genetic secrets (ADR-0025).
func (r *RegistryRepo) CollectUserDataExport(ctx context.Context, userID uuid.UUID, now time.Time) (domain.UserDataExport, error) {
	if err := r.ensureReady(); err != nil {
		return domain.UserDataExport{}, err
	}

	exp := domain.UserDataExport{
		SchemaVersion:       userDataExportSchemaVersion,
		UserID:              userID.String(),
		GeneratedAt:         now.UTC().Format(time.RFC3339),
		OwnedCharacters:     []domain.ExportOwnedCharacter{},
		NPCClaims:           []domain.ExportNPCClaim{},
		OwnershipAgreements: []domain.ExportOwnershipAgreement{},
		Transfers:           []domain.ExportTransferRecord{},
		GroupActivations:    []domain.ExportGroupParticipation{},
	}

	err := withTx(ctx, r.pool, pgx.RepeatableRead, func(txCtx context.Context, tx pgx.Tx) error {
		// 1. Owned characters
		charRows, err := tx.Query(txCtx, `
			SELECT id, name_enc, gender, blood_type, creation_source,
			       lifecycle_state, life_simulation_status, date_of_birth,
			       date_of_death, origin_group_id, created_at
			FROM character_registry.characters
			WHERE owner_user_id = $1
			ORDER BY id ASC
		`, userID)
		if err != nil {
			return fmt.Errorf("export owned characters: %w", mapPGError(err))
		}
		for charRows.Next() {
			var (
				id                                          uuid.UUID
				nameEnc                                     []byte
				gender, blood, source, lifeState, lifeStats string
				dob, dod                                    *time.Time
				originGroup                                 *uuid.UUID
				createdAt                                   time.Time
			)
			if scanErr := charRows.Scan(&id, &nameEnc, &gender, &blood, &source, &lifeState, &lifeStats, &dob, &dod, &originGroup, &createdAt); scanErr != nil {
				charRows.Close()
				return scanErr
			}
			var name string
			if len(nameEnc) > 0 {
				plain, decErr := r.keyRing.Open(txCtx, crypto.ColumnAAD(schemaName, "characters", "name_enc", id.String()), nameEnc)
				if decErr != nil {
					charRows.Close()
					return decErr
				}
				name = string(plain)
			}
			rec := domain.ExportOwnedCharacter{
				CharacterID:          id.String(),
				Name:                 name,
				Gender:               gender,
				BloodType:            blood,
				CreationSource:       source,
				LifecycleState:       lifeState,
				LifeSimulationStatus: lifeStats,
				CreatedAt:            createdAt.UTC().Format(time.RFC3339),
			}
			if dob != nil {
				s := dob.UTC().Format(time.DateOnly)
				rec.DateOfBirth = &s
			}
			if dod != nil {
				s := dod.UTC().Format(time.DateOnly)
				rec.DateOfDeath = &s
			}
			if originGroup != nil {
				s := originGroup.String()
				rec.OriginGroupID = &s
			}
			exp.OwnedCharacters = append(exp.OwnedCharacters, rec)
		}
		if rErr := charRows.Err(); rErr != nil {
			charRows.Close()
			return rErr
		}
		charRows.Close()

		// 2. NPC ownership claims by subject
		claimRows, err := tx.Query(txCtx, `
			SELECT id, character_id, target_group_id, reference_sim_date, status, claimed_at
			FROM character_registry.npc_ownership_claims
			WHERE claiming_user_id = $1
			ORDER BY claimed_at ASC, id ASC
		`, userID)
		if err != nil {
			return fmt.Errorf("export npc claims: %w", mapPGError(err))
		}
		for claimRows.Next() {
			var (
				id, cid, gid uuid.UUID
				refD         time.Time
				status       string
				claimedAt    time.Time
			)
			if scanErr := claimRows.Scan(&id, &cid, &gid, &refD, &status, &claimedAt); scanErr != nil {
				claimRows.Close()
				return scanErr
			}
			exp.NPCClaims = append(exp.NPCClaims, domain.ExportNPCClaim{
				ClaimID:          id.String(),
				CharacterID:      cid.String(),
				TargetGroupID:    gid.String(),
				ReferenceSimDate: refD.UTC().Format(time.DateOnly),
				Status:           status,
				ClaimedAt:        claimedAt.UTC().Format(time.RFC3339),
			})
		}
		if rErr := claimRows.Err(); rErr != nil {
			claimRows.Close()
			return rErr
		}
		claimRows.Close()

		// 3. Ownership agreements (third-party co-parent UUIDs scrubbed)
		agrRows, err := tx.Query(txCtx, `
			SELECT id, character_id, mother_player_id, father_player_id,
			       proposed_owner_user_id, status, created_at, agreed_at
			FROM character_registry.ownership_agreements
			WHERE mother_player_id = $1 OR father_player_id = $1 OR proposed_owner_user_id = $1
			ORDER BY id ASC
		`, userID)
		if err != nil {
			return fmt.Errorf("export ownership agreements: %w", mapPGError(err))
		}
		for agrRows.Next() {
			var (
				id, cid, proposed uuid.UUID
				momID, dadID      *uuid.UUID
				status            string
				createdAt         time.Time
				agreedAt          *time.Time
			)
			if scanErr := agrRows.Scan(&id, &cid, &momID, &dadID, &proposed, &status, &createdAt, &agreedAt); scanErr != nil {
				agrRows.Close()
				return scanErr
			}
			role := "PROPOSED_OWNER"
			switch {
			case momID != nil && *momID == userID:
				role = "MOTHER_OWNER"
			case dadID != nil && *dadID == userID:
				role = "FATHER_OWNER"
			}
			rec := domain.ExportOwnershipAgreement{
				AgreementID:         id.String(),
				CharacterID:         cid.String(),
				SubjectParentRole:   role,
				ProposedOwnerIsSelf: proposed == userID,
				Status:              string(agreementStatusFromDB(status)),
				CreatedAt:           createdAt.UTC().Format(time.RFC3339),
			}
			if agreedAt != nil {
				s := agreedAt.UTC().Format(time.RFC3339)
				rec.ResolvedAt = &s
			}
			exp.OwnershipAgreements = append(exp.OwnershipAgreements, rec)
		}
		if rErr := agrRows.Err(); rErr != nil {
			agrRows.Close()
			return rErr
		}
		agrRows.Close()

		// 4. Own character transfers (counterparty notes & GM reasons never exposed)
		trRows, err := tx.Query(txCtx, `
			SELECT id, character_id, transfer_type, transfer_scope, group_id,
			       from_user_id, to_user_id, initiator_user_id, status, cancellation_reason,
			       prolongation_count, expires_at, completed_at, is_reversible, note_enc, created_at
			FROM character_registry.character_transfers
			WHERE from_user_id = $1 OR to_user_id = $1
			ORDER BY id ASC
		`, userID)
		if err != nil {
			return fmt.Errorf("export character transfers: %w", mapPGError(err))
		}
		for trRows.Next() {
			var (
				tid, cid, fromID, toID, initID uuid.UUID
				gid                            *uuid.UUID
				tType, tScope, status          string
				cancelReason                   *string
				prolongCount                   int32
				expiresAt, createdAt           time.Time
				completedAt                    *time.Time
				isRev                          bool
				noteEnc                        []byte
			)
			if scanErr := trRows.Scan(
				&tid, &cid, &tType, &tScope, &gid,
				&fromID, &toID, &initID, &status, &cancelReason,
				&prolongCount, &expiresAt, &completedAt, &isRev, &noteEnc, &createdAt,
			); scanErr != nil {
				trRows.Close()
				return scanErr
			}
			dir := "INCOMING"
			if fromID == userID {
				dir = "OUTGOING"
			}
			var ownNote string
			if initID == userID && len(noteEnc) > 0 {
				plain, decErr := r.keyRing.Open(txCtx, crypto.ColumnAAD(schemaName, "character_transfers", "note_enc", tid.String()), noteEnc)
				if decErr == nil {
					ownNote = string(plain)
				}
			}
			rec := domain.ExportTransferRecord{
				TransferID:        tid.String(),
				CharacterID:       cid.String(),
				TransferType:      tType,
				TransferScope:     tScope,
				SubjectDirection:  dir,
				Status:            status,
				CancellationCode:  cancelReason,
				ProlongationCount: prolongCount,
				ExpiresAt:         expiresAt.UTC().Format(time.RFC3339),
				IsReversible:      isRev,
				InitiatorNote:     ownNote,
				CreatedAt:         createdAt.UTC().Format(time.RFC3339),
			}
			if gid != nil {
				s := gid.String()
				rec.GroupID = &s
			}
			if completedAt != nil {
				s := completedAt.UTC().Format(time.RFC3339)
				rec.CompletedAt = &s
			}
			exp.Transfers = append(exp.Transfers, rec)
		}
		if rErr := trRows.Err(); rErr != nil {
			trRows.Close()
			return rErr
		}
		trRows.Close()

		// 5. Group participations activated by subject
		gpRows, err := tx.Query(txCtx, `
			SELECT id, group_id, character_id, participation_role, simulation_mode,
			       entry_sim_date, exit_sim_date, status
			FROM character_registry.group_character_participations
			WHERE activated_by_user_id = $1
			ORDER BY id ASC
		`, userID)
		if err != nil {
			return fmt.Errorf("export group participations: %w", mapPGError(err))
		}
		for gpRows.Next() {
			var (
				pid, gid, cid      uuid.UUID
				role, mode, status string
				entrySim           time.Time
				exitSim            *time.Time
			)
			if scanErr := gpRows.Scan(&pid, &gid, &cid, &role, &mode, &entrySim, &exitSim, &status); scanErr != nil {
				gpRows.Close()
				return scanErr
			}
			rec := domain.ExportGroupParticipation{
				ParticipationID:   pid.String(),
				GroupID:           gid.String(),
				CharacterID:       cid.String(),
				ParticipationRole: role,
				SimulationMode:    mode,
				EntrySimDate:      entrySim.UTC().Format(time.RFC3339),
				Status:            status,
			}
			if exitSim != nil {
				s := exitSim.UTC().Format(time.RFC3339)
				rec.ExitSimDate = &s
			}
			exp.GroupActivations = append(exp.GroupActivations, rec)
		}
		if rErr := gpRows.Err(); rErr != nil {
			gpRows.Close()
			return rErr
		}
		gpRows.Close()
		return nil
	})
	return exp, err
}

// ApplyUserErasure executes idempotent GDPR Art. 17 handling in character_registry:
// sets owner_user_id = NULL on all owned characters (preserving shared REPLAY_IMMUTABLE
// descendant family trees), cancels pending transfers with USER_INACTIVE and scrubs
// initiator notes, closes pending agreements, rejects pending NPC claims, and emits
// outbox events for canceled transfers (ADR-0025).
func (r *RegistryRepo) ApplyUserErasure(
	ctx context.Context,
	userID uuid.UUID,
	now time.Time,
	cancelEventBuilder func(ref CancelledTransferRef) (*domain.OutboxEvent, error),
) (domain.ErasureResult, error) {
	if err := r.ensureReady(); err != nil {
		return domain.ErasureResult{}, err
	}
	if userID.IsNil() {
		return domain.ErasureResult{}, fmt.Errorf("%w: user_id must not be nil", domain.ErrInvalidArgument)
	}

	var result domain.ErasureResult
	utcNow := now.UTC()

	err := withTx(ctx, r.pool, pgx.ReadCommitted, func(txCtx context.Context, tx pgx.Tx) error {
		// 1. Non-destructive character detachment preserving all shared lineages.
		detTag, detErr := tx.Exec(txCtx, `
			UPDATE character_registry.characters
			SET owner_user_id = NULL, updated_at = now()
			WHERE owner_user_id = $1
		`, userID)
		if detErr != nil {
			return fmt.Errorf("detach erased user characters: %w", mapPGError(detErr))
		}
		result.DetachedCharacterCount = int(detTag.RowsAffected())

		// 2. Cancel open PENDING transfers cleanly (leaving completed/terminal immutable rows intact).
		trRows, trErr := tx.Query(txCtx, `
			UPDATE character_registry.character_transfers
			SET status = 'CANCELLED',
			    cancellation_reason = 'USER_INACTIVE',
			    note_enc = CASE WHEN initiator_user_id = $1 THEN NULL ELSE note_enc END
			WHERE status = 'PENDING'
			  AND (from_user_id = $1 OR to_user_id = $1)
			RETURNING id, character_id, group_id
		`, userID)
		if trErr != nil {
			return fmt.Errorf("cancel pending transfers for erased user: %w", mapPGError(trErr))
		}
		var cancelledRefs []CancelledTransferRef
		for trRows.Next() {
			var ref CancelledTransferRef
			if scanErr := trRows.Scan(&ref.TransferID, &ref.CharacterID, &ref.GroupID); scanErr != nil {
				trRows.Close()
				return scanErr
			}
			cancelledRefs = append(cancelledRefs, ref)
		}
		if rErr := trRows.Err(); rErr != nil {
			trRows.Close()
			return rErr
		}
		trRows.Close()
		result.CancelledPendingTransfers = len(cancelledRefs)

		for _, ref := range cancelledRefs {
			if cancelEventBuilder != nil {
				evt, bErr := cancelEventBuilder(ref)
				if bErr != nil {
					return bErr
				}
				if evt != nil {
					if _, enqErr := r.outbox.enqueue(txCtx, tx, *evt); enqErr != nil {
						return enqErr
					}
				}
			}
		}

		// 3. Close open PENDING parental ownership agreements while preserving CHECK constraint validity.
		agrTag, agrErr := tx.Exec(txCtx, `
			UPDATE character_registry.ownership_agreements
			SET status = 'REJECTED', agreed_at = $2
			WHERE status = 'PENDING'
			  AND (mother_player_id = $1 OR father_player_id = $1 OR proposed_owner_user_id = $1)
		`, userID, utcNow)
		if agrErr != nil {
			return fmt.Errorf("close pending ownership agreements for erased user: %w", mapPGError(agrErr))
		}
		result.ClosedPendingAgreements = int(agrTag.RowsAffected())

		// 4. Reject open PENDING_GM_APPROVAL NPC claims by erased user.
		clTag, clErr := tx.Exec(txCtx, `
			UPDATE character_registry.npc_ownership_claims
			SET status = 'REJECTED'
			WHERE claiming_user_id = $1 AND status = 'PENDING_GM_APPROVAL'
		`, userID)
		if clErr != nil {
			return fmt.Errorf("reject pending npc claims for erased user: %w", mapPGError(clErr))
		}
		result.RejectedPendingClaims = int(clTag.RowsAffected())
		return nil
	})
	return result, err
}

func loadAgreementByIDTx(ctx context.Context, tx pgx.Tx, agreementID uuid.UUID, forUpdate bool) (domain.OwnershipAgreement, error) {
	query := `
		SELECT oa.id, oa.character_id, c.origin_group_id,
		       oa.mother_player_id, oa.father_player_id, oa.proposed_owner_user_id,
		       oa.status, oa.mother_accepted_at, oa.father_accepted_at,
		       oa.created_at, oa.agreed_at
		FROM character_registry.ownership_agreements oa
		JOIN character_registry.characters c ON c.id = oa.character_id
		WHERE oa.id = $1
	`
	if forUpdate {
		query += ` FOR UPDATE OF oa`
	}
	agr, err := scanAgreementRow(tx.QueryRow(ctx, query, agreementID))
	if err != nil {
		return domain.OwnershipAgreement{}, mapPGError(err)
	}
	return agr, nil
}

type scannableRow interface {
	Scan(dest ...any) error
}

func scanAgreementRow(row scannableRow) (domain.OwnershipAgreement, error) {
	var (
		agr        domain.OwnershipAgreement
		statusStr  string
		motherAt   *time.Time
		fatherAt   *time.Time
		resolvedAt *time.Time
	)
	if err := row.Scan(
		&agr.ID,
		&agr.ChildCharacterID,
		&agr.OriginGroupID,
		&agr.MotherOwnerUserID,
		&agr.FatherOwnerUserID,
		&agr.ProposedOwnerUserID,
		&statusStr,
		&motherAt,
		&fatherAt,
		&agr.CreatedAt,
		&resolvedAt,
	); err != nil {
		return domain.OwnershipAgreement{}, err
	}
	agr.Status = agreementStatusFromDB(statusStr)
	agr.MotherOwnerAccepted = motherAt != nil
	agr.FatherOwnerAccepted = fatherAt != nil
	agr.ResolvedAt = resolvedAt
	return agr, nil
}

func agreementStatusFromDB(s string) domain.OwnershipAgreementStatus {
	if s == "REJECTED" {
		return domain.AgreementStatusContested
	}
	return domain.OwnershipAgreementStatus(s)
}

func agreementStatusToDB(s domain.OwnershipAgreementStatus) string {
	if s == domain.AgreementStatusContested {
		return "REJECTED"
	}
	return string(s)
}
