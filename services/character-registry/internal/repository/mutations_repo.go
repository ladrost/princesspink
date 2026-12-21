// SPDX-License-Identifier: BSD-3-Clause

package repository

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/ladrost/princesspink/libs/crypto"
	"github.com/ladrost/princesspink/libs/uuid"
	"github.com/ladrost/princesspink/services/character-registry/internal/domain"
)

// ApplyWeightParams configures an audited GM LIVE_PRIMARY weight adjustment.
type ApplyWeightParams struct {
	Actor               domain.Actor
	GroupID             uuid.UUID
	CharacterID         uuid.UUID
	NewWeightKG         float32
	Reason              string
	AtSim               time.Time
	Policy              domain.WeightAdjustmentConfig
	ServiceVersion      string
	HistoryEventBuilder func(entry domain.AttributeHistoryEntry) (*domain.OutboxEvent, error)
	WeightEventBuilder  func(groupID, charID uuid.UUID, newWeightKG float32, atSim time.Time) (*domain.OutboxEvent, error)
}

// ApplyWeightResult returns updated anthropometrics and the appended immutable
// history entry.
type ApplyWeightResult struct {
	HeightCM     *float32
	WeightKG     float32
	UpdatedAtSim time.Time
	HistoryEntry domain.AttributeHistoryEntry
}

// ApplyHealthParams configures a bounded LIVE_PRIMARY Player/GM health or
// GM-only vaginismus adjustment.
type ApplyHealthParams struct {
	Actor               domain.Actor
	GroupID             uuid.UUID
	CharacterID         uuid.UUID
	IndicatorCode       domain.HealthIndicatorCode
	NewValue            string
	Reason              string
	AtSim               time.Time
	Policy              domain.HealthAdjustmentConfig
	ServiceVersion      string
	HistoryEventBuilder func(entry domain.AttributeHistoryEntry) (*domain.OutboxEvent, error)
	HealthEventBuilder  func(groupID, charID uuid.UUID, code domain.HealthIndicatorCode, atSim time.Time) (*domain.OutboxEvent, error)
}

// ApplyHealthResult returns updated 9-indicator health state and appended ledger entry.
type ApplyHealthResult struct {
	Health       domain.HealthProfile
	HistoryEntry domain.AttributeHistoryEntry
}

// ToggleDrugParams configures gender-filtered VIAGRA or CONTRACEPTION_PILL
// toggles strictly in LIVE_PRIMARY mode.
type ToggleDrugParams struct {
	Actor               domain.Actor
	GroupID             *uuid.UUID
	CharacterID         uuid.UUID
	DrugCode            domain.MedicalDrugCode
	Active              bool
	AtSim               time.Time
	ServiceVersion      string
	HistoryEventBuilder func(entry domain.AttributeHistoryEntry) (*domain.OutboxEvent, error)
	DrugEventBuilder    func(groupID *uuid.UUID, charID uuid.UUID, code domain.MedicalDrugCode, active bool, atSim time.Time) (*domain.OutboxEvent, error)
}

// ToggleDrugResult returns the persisted drug interval and immutable ledger entry.
type ToggleDrugResult struct {
	Drug         domain.MedicalDrugInterval
	HistoryEntry domain.AttributeHistoryEntry
}

// ApplyWeightAdjustment applies an audited GM weight change strictly during
// LIVE_PRIMARY play, enforcing REPLAY_IMMUTABLE, BMI/delta/cooldown policies,
// encrypted audit rationale, immutable ledger append, and transactional outbox.
func (r *RegistryRepo) ApplyWeightAdjustment(ctx context.Context, p ApplyWeightParams) (ApplyWeightResult, error) {
	if err := r.ensureReady(); err != nil {
		return ApplyWeightResult{}, err
	}

	atSim := p.AtSim.UTC().Truncate(time.Microsecond)
	var out ApplyWeightResult

	err := withTx(ctx, r.pool, pgx.ReadCommitted, func(txCtx context.Context, tx pgx.Tx) error {
		identity, err := r.loadCharacterIdentityTx(txCtx, tx, p.CharacterID, true)
		if err != nil {
			return err
		}
		if liveErr := verifyLivePrimaryMutableTx(txCtx, tx, identity, p.GroupID, atSim); liveErr != nil {
			return liveErr
		}

		if p.Policy.CooldownSimDays > 0 {
			var lastAdj time.Time
			cdErr := tx.QueryRow(txCtx, `
				SELECT adjusted_at_sim
				FROM character_registry.weight_adjustments
				WHERE character_id = $1
				ORDER BY adjusted_at_sim DESC
				LIMIT 1
			`, p.CharacterID).Scan(&lastAdj)
			if cdErr == nil && atSim.Sub(lastAdj.UTC()) < time.Duration(p.Policy.CooldownSimDays)*24*time.Hour {
				return fmt.Errorf("%w: WEIGHT_ADJUSTMENT_COOLDOWN_ACTIVE", domain.ErrFailedPrecondition)
			} else if cdErr != nil && !errors.Is(cdErr, pgx.ErrNoRows) {
				return fmt.Errorf("check weight adjustment cooldown: %w", mapPGError(cdErr))
			}
		}

		var prevWeight float32
		if identity.WeightKG != nil {
			prevWeight = *identity.WeightKG
		}
		if boundErr := domain.ValidateWeightAdjustmentBounds(identity.HeightCM, prevWeight, p.NewWeightKG, p.Policy); boundErr != nil {
			return boundErr
		}

		adjID, err := uuid.NewV7()
		if err != nil {
			return fmt.Errorf("generate weight_adjustments uuidv7: %w", err)
		}
		reasonEnc, err := r.keyRing.Seal(txCtx, crypto.ColumnAAD(schemaName, "weight_adjustments", "reason_enc", adjID.String()), []byte(p.Reason))
		if err != nil {
			return fmt.Errorf("seal weight_adjustments.reason_enc: %w", err)
		}
		if prevWeight <= 0 {
			prevWeight = p.NewWeightKG
		}
		if _, insErr := tx.Exec(txCtx, `
			INSERT INTO character_registry.weight_adjustments (
				id, character_id, group_id, adjusted_by_gm_id,
				previous_weight_kg, new_weight_kg, reason_enc, adjusted_at_sim
			)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		`, adjID, p.CharacterID, p.GroupID, p.Actor.UserID, prevWeight, p.NewWeightKG, reasonEnc, atSim); insErr != nil {
			return fmt.Errorf("insert weight_adjustments: %w", mapPGError(insErr))
		}

		var prevJSON []byte
		if identity.WeightKG != nil {
			prevJSON = []byte(strconv.FormatFloat(float64(*identity.WeightKG), 'f', 2, 32))
		}
		newJSON := []byte(strconv.FormatFloat(float64(p.NewWeightKG), 'f', 2, 32))

		entry, err := r.appendAttributeHistoryTx(txCtx, tx, identity, AppendHistoryParams{
			CharacterID:       p.CharacterID,
			SourceGroupID:     &p.GroupID,
			EffectiveAtSim:    atSim,
			AttributeDomain:   domain.AttributeDomainAnthropometric,
			AttributeKey:      "weight_kg",
			PreviousValueJSON: prevJSON,
			NewValueJSON:      newJSON,
			ChangeSource:      domain.HistorySourceGMAdjustment,
			ServiceVersion:    p.ServiceVersion,
			OutboxBuilder:     p.HistoryEventBuilder,
		}, atSim)
		if err != nil {
			return err
		}

		if p.WeightEventBuilder != nil {
			wEvt, wErr := p.WeightEventBuilder(p.GroupID, p.CharacterID, p.NewWeightKG, atSim)
			if enqErr := r.enqueueOptionalEvent(txCtx, tx, wEvt, wErr); enqErr != nil {
				return enqErr
			}
		}

		out = ApplyWeightResult{
			HeightCM:     identity.HeightCM,
			WeightKG:     p.NewWeightKG,
			UpdatedAtSim: atSim,
			HistoryEntry: entry,
		}
		return nil
	})
	return out, err
}

// ApplyHealthAdjustment enforces LIVE_PRIMARY mutability, ownership for PLAYER
// callers, tier shift & cooldown policies, encrypted audit logging, frontier
// profile updates, immutable ledger append, and transactional outbox emission.
func (r *RegistryRepo) ApplyHealthAdjustment(ctx context.Context, p ApplyHealthParams) (ApplyHealthResult, error) {
	if err := r.ensureReady(); err != nil {
		return ApplyHealthResult{}, err
	}

	atSim := p.AtSim.UTC().Truncate(time.Microsecond)
	var out ApplyHealthResult

	err := withTx(ctx, r.pool, pgx.ReadCommitted, func(txCtx context.Context, tx pgx.Tx) error {
		identity, err := r.loadCharacterIdentityTx(txCtx, tx, p.CharacterID, true)
		if err != nil {
			return err
		}
		if p.Actor.Role == domain.RolePlayer {
			if identity.OwnerUserID == nil || *identity.OwnerUserID != p.Actor.UserID {
				return fmt.Errorf("%w: players may only adjust lifestyle indicators on their own characters", domain.ErrPermissionDenied)
			}
		}
		if liveErr := verifyLivePrimaryMutableTx(txCtx, tx, identity, p.GroupID, atSim); liveErr != nil {
			return liveErr
		}

		if p.Policy.CooldownSimDays > 0 {
			var lastAdj time.Time
			cdErr := tx.QueryRow(txCtx, `
				SELECT adjusted_at_sim
				FROM character_registry.health_adjustments
				WHERE character_id = $1 AND indicator_code = $2
				ORDER BY adjusted_at_sim DESC
				LIMIT 1
			`, p.CharacterID, string(p.IndicatorCode)).Scan(&lastAdj)
			if cdErr == nil && atSim.Sub(lastAdj.UTC()) < time.Duration(p.Policy.CooldownSimDays)*24*time.Hour {
				return fmt.Errorf("%w: HEALTH_ADJUSTMENT_COOLDOWN_ACTIVE", domain.ErrFailedPrecondition)
			} else if cdErr != nil && !errors.Is(cdErr, pgx.ErrNoRows) {
				return fmt.Errorf("check health adjustment cooldown: %w", mapPGError(cdErr))
			}
		}

		hp, err := loadHealthProfile(txCtx, tx, p.CharacterID)
		if err != nil {
			return err
		}
		if hp == nil && p.IndicatorCode != domain.HealthIndicatorVaginismus {
			return fmt.Errorf("%w: character health profile is not initialized", domain.ErrFailedPrecondition)
		}
		var fr *domain.FemaleReproductiveProfile
		if identity.Gender == domain.GenderFemale {
			fr, err = loadFemaleProfile(txCtx, tx, p.CharacterID)
			if err != nil {
				return err
			}
		}

		prevVal, normNew, attrDomain, err := domain.ValidateHealthAdjustmentValue(
			p.IndicatorCode, identity.Gender, hp, fr, p.NewValue, p.Policy.MaxTierShiftPerAdjustment,
		)
		if err != nil {
			return err
		}

		adjID, err := uuid.NewV7()
		if err != nil {
			return fmt.Errorf("generate health_adjustments uuidv7: %w", err)
		}
		prevEnc, err := r.keyRing.Seal(txCtx, crypto.ColumnAAD(schemaName, "health_adjustments", "previous_value_enc", adjID.String()), []byte(prevVal))
		if err != nil {
			return err
		}
		newEnc, err := r.keyRing.Seal(txCtx, crypto.ColumnAAD(schemaName, "health_adjustments", "new_value_enc", adjID.String()), []byte(normNew))
		if err != nil {
			return err
		}
		reasonEnc, err := r.keyRing.Seal(txCtx, crypto.ColumnAAD(schemaName, "health_adjustments", "reason_enc", adjID.String()), []byte(p.Reason))
		if err != nil {
			return err
		}

		if _, insErr := tx.Exec(txCtx, `
			INSERT INTO character_registry.health_adjustments (
				id, character_id, group_id, adjusted_by_user_id, actor_role,
				indicator_code, previous_value_enc, new_value_enc, reason_enc, adjusted_at_sim
			)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
		`, adjID, p.CharacterID, p.GroupID, p.Actor.UserID, string(p.Actor.Role),
			string(p.IndicatorCode), prevEnc, newEnc, reasonEnc, atSim); insErr != nil {
			return fmt.Errorf("insert health_adjustments: %w", mapPGError(insErr))
		}

		if updErr := updateHealthFrontierTx(txCtx, tx, p.CharacterID, p.IndicatorCode, normNew, atSim); updErr != nil {
			return updErr
		}

		changeSource := domain.HistorySourceRPLifestyle
		if p.Actor.Role == domain.RoleGameMaster {
			changeSource = domain.HistorySourceGMAdjustment
		}

		prevJSON, newJSON, err := marshalHealthHistoryValues(p.IndicatorCode, prevVal, normNew)
		if err != nil {
			return err
		}

		entry, err := r.appendAttributeHistoryTx(txCtx, tx, identity, AppendHistoryParams{
			CharacterID:       p.CharacterID,
			SourceGroupID:     &p.GroupID,
			EffectiveAtSim:    atSim,
			AttributeDomain:   attrDomain,
			AttributeKey:      p.IndicatorCode.AttributeKey(),
			PreviousValueJSON: prevJSON,
			NewValueJSON:      newJSON,
			ChangeSource:      changeSource,
			ServiceVersion:    p.ServiceVersion,
			OutboxBuilder:     p.HistoryEventBuilder,
		}, atSim)
		if err != nil {
			return err
		}

		if p.HealthEventBuilder != nil {
			hEvt, hErr := p.HealthEventBuilder(p.GroupID, p.CharacterID, p.IndicatorCode, atSim)
			if enqErr := r.enqueueOptionalEvent(txCtx, tx, hEvt, hErr); enqErr != nil {
				return enqErr
			}
		}

		updatedHP, err := loadHealthProfile(txCtx, tx, p.CharacterID)
		if err != nil {
			return err
		}
		if updatedHP != nil {
			out.Health = *updatedHP
		}
		out.HistoryEntry = entry
		return nil
	})
	return out, err
}

// ToggleMedicalDrug toggles gender-eligible VIAGRA or CONTRACEPTION_PILL
// strictly in LIVE_PRIMARY mode, verifying medical_drug_catalog eligibility,
// persisting character_medical_drugs, appending history, and emitting outbox events.
func (r *RegistryRepo) ToggleMedicalDrug(ctx context.Context, p ToggleDrugParams) (ToggleDrugResult, error) {
	if err := r.ensureReady(); err != nil {
		return ToggleDrugResult{}, err
	}

	atSim := p.AtSim.UTC().Truncate(time.Microsecond)
	var out ToggleDrugResult

	err := withTx(ctx, r.pool, pgx.ReadCommitted, func(txCtx context.Context, tx pgx.Tx) error {
		identity, err := r.loadCharacterIdentityTx(txCtx, tx, p.CharacterID, true)
		if err != nil {
			return err
		}
		if p.Actor.Role == domain.RolePlayer {
			if identity.OwnerUserID == nil || *identity.OwnerUserID != p.Actor.UserID {
				return fmt.Errorf("%w: players may only toggle medical drugs on their own characters", domain.ErrPermissionDenied)
			}
		}
		if identity.LifeSimulationStatus == domain.LifeSimulationStatusCompleted ||
			(identity.SimulatedUntilSim != nil && !atSim.After(identity.SimulatedUntilSim.UTC())) {
			return fmt.Errorf("%w: medical drug toggles are blocked on REPLAY_IMMUTABLE history", domain.ErrReplayImmutable)
		}
		if identity.LifecycleState == domain.LifecycleDeceased || identity.DateOfBirth == nil ||
			domain.SimDateFromTimeUTC(atSim).Before(*identity.DateOfBirth) ||
			(identity.DateOfDeath != nil && !domain.SimDateFromTimeUTC(atSim).Before(*identity.DateOfDeath)) {
			return fmt.Errorf("%w: character must be ALIVE at at_sim", domain.ErrFailedPrecondition)
		}
		if identity.DateOfBirth.AgeYearsAt(domain.SimDateFromTimeUTC(atSim)) < 18 {
			return fmt.Errorf("%w: systemic medical drugs require adult age (>= 18)", domain.ErrFailedPrecondition)
		}

		activeLive, err := loadActiveLiveGroupID(txCtx, tx, p.CharacterID)
		if err != nil {
			return err
		}
		if p.GroupID != nil {
			if activeLive == nil || *activeLive != *p.GroupID {
				return fmt.Errorf("%w: character does not hold an active LIVE_PRIMARY participation in group %s", domain.ErrReplayImmutable, p.GroupID)
			}
		} else if activeLive == nil {
			return fmt.Errorf("%w: LIVE_PRIMARY group context is required for medical drug toggles", domain.ErrFailedPrecondition)
		}
		effectiveGroupID := activeLive

		var eligibleGender string
		if catErr := tx.QueryRow(txCtx, `
			SELECT eligible_gender
			FROM character_registry.medical_drug_catalog
			WHERE drug_code = $1
		`, string(p.DrugCode)).Scan(&eligibleGender); catErr != nil {
			return fmt.Errorf("query medical_drug_catalog: %w", mapPGError(catErr))
		}
		if eligibleGender != "ALL" && string(identity.Gender) != eligibleGender {
			return fmt.Errorf("%w: drug %s requires gender %s (character is %s)", domain.ErrFailedPrecondition, p.DrugCode, eligibleGender, identity.Gender)
		}

		var persisted domain.MedicalDrugInterval
		if p.Active {
			drugRowID, idErr := uuid.NewV7()
			if idErr != nil {
				return idErr
			}
			if _, insErr := tx.Exec(txCtx, `
				INSERT INTO character_registry.character_medical_drugs (
					id, character_id, drug_code, is_active,
					started_at_sim, stopped_at_sim, updated_by_user_id, updated_at_sim
				)
				VALUES ($1, $2, $3, true, $4, NULL, $5, $4)
			`, drugRowID, p.CharacterID, string(p.DrugCode), atSim, p.Actor.UserID); insErr != nil {
				return fmt.Errorf("activate medical drug %s: %w", p.DrugCode, mapPGError(insErr))
			}
			persisted = domain.MedicalDrugInterval{
				DrugCode:     p.DrugCode,
				IsActive:     true,
				StartedAtSim: atSim,
			}
		} else {
			if updErr := tx.QueryRow(txCtx, `
				UPDATE character_registry.character_medical_drugs
				SET is_active = false, stopped_at_sim = $3,
				    updated_by_user_id = $4, updated_at_sim = $3
				WHERE character_id = $1 AND drug_code = $2 AND is_active = true
				RETURNING started_at_sim, stopped_at_sim
			`, p.CharacterID, string(p.DrugCode), atSim, p.Actor.UserID).Scan(&persisted.StartedAtSim, &persisted.StoppedAtSim); updErr != nil {
				if errors.Is(updErr, pgx.ErrNoRows) {
					return fmt.Errorf("%w: medical drug %s is not currently active", domain.ErrFailedPrecondition, p.DrugCode)
				}
				return fmt.Errorf("deactivate medical drug %s: %w", p.DrugCode, mapPGError(updErr))
			}
			persisted.DrugCode = p.DrugCode
			persisted.IsActive = false
		}

		prevBool := !p.Active
		prevJSON := []byte(strconv.FormatBool(prevBool))
		newJSON := []byte(strconv.FormatBool(p.Active))

		entry, err := r.appendAttributeHistoryTx(txCtx, tx, identity, AppendHistoryParams{
			CharacterID:       p.CharacterID,
			SourceGroupID:     effectiveGroupID,
			EffectiveAtSim:    atSim,
			AttributeDomain:   domain.AttributeDomainMedication,
			AttributeKey:      "medical_drug:" + string(p.DrugCode),
			PreviousValueJSON: prevJSON,
			NewValueJSON:      newJSON,
			ChangeSource:      domain.HistorySourceRPMedication,
			ServiceVersion:    p.ServiceVersion,
			OutboxBuilder:     p.HistoryEventBuilder,
		}, atSim)
		if err != nil {
			return err
		}

		if p.DrugEventBuilder != nil {
			dEvt, dErr := p.DrugEventBuilder(effectiveGroupID, p.CharacterID, p.DrugCode, p.Active, atSim)
			if enqErr := r.enqueueOptionalEvent(txCtx, tx, dEvt, dErr); enqErr != nil {
				return enqErr
			}
		}

		out = ToggleDrugResult{
			Drug:         persisted,
			HistoryEntry: entry,
		}
		return nil
	})
	return out, err
}

func verifyLivePrimaryMutableTx(
	ctx context.Context,
	tx pgx.Tx,
	identity domain.CharacterIdentity,
	groupID uuid.UUID,
	atSim time.Time,
) error {
	if identity.LifeSimulationStatus == domain.LifeSimulationStatusCompleted ||
		(identity.SimulatedUntilSim != nil && !atSim.After(identity.SimulatedUntilSim.UTC())) {
		return fmt.Errorf("%w: non-pregnancy adjustments are forbidden on COMPLETED or past simulated history", domain.ErrReplayImmutable)
	}
	atDate := domain.SimDateFromTimeUTC(atSim)
	if identity.LifecycleState == domain.LifecycleDeceased || identity.DateOfBirth == nil ||
		atDate.Before(*identity.DateOfBirth) || (identity.DateOfDeath != nil && !atDate.Before(*identity.DateOfDeath)) {
		return fmt.Errorf("%w: character must be ALIVE at at_sim", domain.ErrFailedPrecondition)
	}
	activeLive, err := loadActiveLiveGroupID(ctx, tx, identity.ID)
	if err != nil {
		return err
	}
	if activeLive == nil || *activeLive != groupID {
		return fmt.Errorf("%w: character is not actively LIVE_PRIMARY inside group %s", domain.ErrReplayImmutable, groupID)
	}
	return nil
}

func updateHealthFrontierTx(
	ctx context.Context,
	tx pgx.Tx,
	charID uuid.UUID,
	code domain.HealthIndicatorCode,
	normNew string,
	atSim time.Time,
) error {
	var sqlStmt string
	switch code {
	case domain.HealthIndicatorHeart:
		sqlStmt = `UPDATE character_registry.character_health_profiles SET heart_health = $2, updated_at_sim = $3 WHERE character_id = $1`
	case domain.HealthIndicatorMuscle:
		sqlStmt = `UPDATE character_registry.character_health_profiles SET muscle_condition = $2, updated_at_sim = $3 WHERE character_id = $1`
	case domain.HealthIndicatorRespiratory:
		sqlStmt = `UPDATE character_registry.character_health_profiles SET respiratory_health = $2, updated_at_sim = $3 WHERE character_id = $1`
	case domain.HealthIndicatorMetabolic:
		sqlStmt = `UPDATE character_registry.character_health_profiles SET metabolic_health = $2, updated_at_sim = $3 WHERE character_id = $1`
	case domain.HealthIndicatorImmune:
		sqlStmt = `UPDATE character_registry.character_health_profiles SET immune_health = $2, updated_at_sim = $3 WHERE character_id = $1`
	case domain.HealthIndicatorSleep:
		sqlStmt = `UPDATE character_registry.character_health_profiles SET sleep_recovery_quality = $2, updated_at_sim = $3 WHERE character_id = $1`
	case domain.HealthIndicatorStress:
		sqlStmt = `UPDATE character_registry.character_health_profiles SET stress_level = $2, updated_at_sim = $3 WHERE character_id = $1`
	case domain.HealthIndicatorVaginismus:
		b := normNew == "true"
		if _, err := tx.Exec(ctx, `
			UPDATE character_registry.character_female_reproductive_profiles
			SET vaginismus = $2, updated_at_sim = $3
			WHERE character_id = $1
		`, charID, b, atSim); err != nil {
			return fmt.Errorf("update vaginismus frontier: %w", mapPGError(err))
		}
		return nil
	default:
		return fmt.Errorf("%w: unsupported health indicator %q", domain.ErrInvalidArgument, code)
	}
	if _, err := tx.Exec(ctx, sqlStmt, charID, normNew, atSim); err != nil {
		return fmt.Errorf("update health frontier %s: %w", code, mapPGError(err))
	}
	return nil
}

func marshalHealthHistoryValues(code domain.HealthIndicatorCode, prevVal, normNew string) ([]byte, []byte, error) {
	if code == domain.HealthIndicatorVaginismus {
		prevB := prevVal == "true"
		newB := normNew == "true"
		p, err := json.Marshal(prevB)
		if err != nil {
			return nil, nil, err
		}
		n, err := json.Marshal(newB)
		if err != nil {
			return nil, nil, err
		}
		return p, n, nil
	}
	p, err := json.Marshal(prevVal)
	if err != nil {
		return nil, nil, err
	}
	n, err := json.Marshal(normNew)
	if err != nil {
		return nil, nil, err
	}
	return p, n, nil
}

func (r *RegistryRepo) enqueueOptionalEvent(txCtx context.Context, tx pgx.Tx, evt *domain.OutboxEvent, buildErr error) error {
	if buildErr != nil {
		return buildErr
	}
	if evt == nil {
		return nil
	}
	_, err := r.outbox.enqueue(txCtx, tx, *evt)
	return err
}
