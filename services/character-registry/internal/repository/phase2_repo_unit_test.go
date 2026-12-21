// SPDX-License-Identifier: BSD-3-Clause

package repository

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/ladrost/princesspink/libs/crypto"
	"github.com/ladrost/princesspink/libs/uuid"
	"github.com/ladrost/princesspink/services/character-registry/internal/domain"
	"github.com/ladrost/princesspink/services/character-registry/internal/refdata"
)

func loadRealDatasetsForRepoUnitTest(t *testing.T) *refdata.LoadedDatasets {
	t.Helper()
	refDir := filepath.Join("..", "..", "..", "..", "data", "refdata")
	ds, err := refdata.LoadAndVerify(
		context.Background(),
		filepath.Join(refDir, "manifest.json"),
		filepath.Join(refDir, "desire_reference_curves.sqlite"),
		filepath.Join(refDir, "mammary_reference_curves.sqlite"),
	)
	if err != nil {
		t.Fatalf("LoadAndVerify: %v", err)
	}
	return ds
}

func TestValidationAndDesireRepoWithStubDB(t *testing.T) {
	t.Parallel()

	ds := loadRealDatasetsForRepoUnitTest(t)
	ring, gamKEK := testKeyRingAndKEKs(t)

	groupID := mustUnitUUID(t)
	ownerID := mustUnitUUID(t)
	maleID := mustUnitUUID(t)
	femaleID := mustUnitUUID(t)
	if femaleID.String() < maleID.String() {
		maleID, femaleID = femaleID, maleID
	}

	effAt := time.Date(1955, 6, 1, 14, 0, 0, 0, time.UTC)
	maleDOB := time.Date(1928, 1, 1, 0, 0, 0, 0, time.UTC)
	femDOB := time.Date(1929, 1, 1, 0, 0, 0, 0, time.UTC)
	malePub := time.Date(1942, 1, 1, 0, 0, 0, 0, time.UTC)
	femMen := time.Date(1942, 1, 1, 0, 0, 0, 0, time.UTC)

	maleNameEnc := mustSealUnit(t, ring, crypto.ColumnAAD(schemaName, "characters", "name_enc", maleID.String()), []byte("Marcus"))
	femNameEnc := mustSealUnit(t, ring, crypto.ColumnAAD(schemaName, "characters", "name_enc", femaleID.String()), []byte("Helena"))
	malePrefsEnc := mustSealUnit(t, ring, crypto.ColumnAAD(schemaName, "character_male_reproductive_profiles", "visual_preferences_enc", maleID.String()), []byte(`{"preferred_breast_size_band":"MEDIUM","breast_preference_tolerance":1.5,"breast_visual_salience":0.8}`))
	femRiskEnc, err := ring.Seal(context.Background(), crypto.ColumnAAD(schemaName, "character_breast_profiles", "breast_cancer_genetic_risk_enc", femaleID.String()), []byte("1.2"))
	if err != nil {
		t.Fatalf("ring.Seal: %v", err)
	}

	hMale, wMale := float32(178), float32(74)
	hFem, wFem := float32(166), float32(60)

	db := &stubDB{
		queryRowFn: func(_ context.Context, sql string, args ...any) pgx.Row {
			var argID uuid.UUID
			if len(args) > 0 {
				if u, ok := args[0].(uuid.UUID); ok {
					argID = u
				}
			}
			switch {
			case strings.Contains(sql, "FOR UPDATE") && !strings.Contains(sql, "owner_user_id"):
				return stubRow{vals: []any{argID}}
			case strings.Contains(sql, "FROM character_registry.characters") && argID == maleID:
				return stubRow{vals: []any{
					maleID, &ownerID, nil, "SYSTEM_SEED", maleNameEnc,
					"MALE", "A+", "ALIVE", "LIVE_SIMULATING",
					nil, nil, &maleDOB, nil, nil, &hMale, &wMale,
				}}
			case strings.Contains(sql, "FROM character_registry.characters") && argID == femaleID:
				return stubRow{vals: []any{
					femaleID, &ownerID, nil, "SYSTEM_SEED", femNameEnc,
					"FEMALE", "O-", "ALIVE", "LIVE_SIMULATING",
					nil, nil, &femDOB, nil, nil, &hFem, &wFem,
				}}
			case strings.Contains(sql, "SELECT group_id, simulation_mode"):
				return stubRow{vals: []any{groupID, "LIVE_PRIMARY"}}
			case strings.Contains(sql, "FROM character_registry.group_character_participations"):
				return stubRow{vals: []any{groupID}}
			case strings.Contains(sql, "SELECT rh_sensitized") && !strings.Contains(sql, "date_of_first_menstruation"):
				return stubRow{vals: []any{false}}
			case strings.Contains(sql, "FROM character_registry.character_health_profiles"):
				return stubRow{vals: []any{
					"HEALTHY_NORMAL", float32(62), "NORMAL", int32(115), int32(75),
					"NORMAL", float32(42), "NORMAL", "NORMAL", "GOOD", "LOW", effAt,
				}}
			case strings.Contains(sql, "FROM character_registry.character_intercourse_profiles"):
				return stubRow{vals: []any{
					float32(85), float32(78), float32(78), int32(40), int32(25),
					float32(1.0), effAt.Add(-time.Hour), "1.0.0", effAt,
				}}
			case strings.Contains(sql, "FROM character_registry.character_male_reproductive_profiles"):
				return stubRow{vals: []any{&malePub, float32(82), float32(85), int32(35), nil, malePrefsEnc, effAt}}
			case strings.Contains(sql, "FROM character_registry.character_female_reproductive_profiles"):
				return stubRow{vals: []any{false, &femMen, &femMen, "REPRODUCTIVE", nil, false, float32(82), effAt}}
			case strings.Contains(sql, "FROM character_registry.character_breast_profiles"):
				return stubRow{vals: []any{
					float32(0.5), float32(1.0), float32(0.6), femRiskEnc,
					float32(420), "MEDIUM", "YOUTHFUL_FIRM", int32(80),
					float32(0), "NONE", int32(0), "1.0.0", effAt,
				}}
			case strings.Contains(sql, "FROM character_registry.character_egg_reserves"):
				return stubRow{vals: []any{femaleID, int32(400000), int32(120000), "egg.sqlite.enc", []byte("dek"), "HOT"}}
			case strings.Contains(sql, "FROM character_registry.ownership_agreements"):
				return stubRow{vals: []any{false}}
			default:
				return stubRow{err: pgx.ErrNoRows}
			}
		},
		queryFn: func(_ context.Context, sql string, args ...any) (pgx.Rows, error) {
			var argID uuid.UUID
			if len(args) > 0 {
				if u, ok := args[0].(uuid.UUID); ok {
					argID = u
				}
			}
			switch {
			case strings.Contains(sql, "FROM character_registry.characters") && strings.Contains(sql, "owner_user_id = $1"):
				return &stubRows{data: [][]any{{maleID}, {femaleID}}}, nil
			case strings.Contains(sql, "FROM character_registry.group_character_participations"):
				return &stubRows{data: [][]any{{
					mustUnitUUID(t), groupID, argID, "PLAYER_CHARACTER", "LIVE_PRIMARY",
					ownerID, effAt.Add(-40 * 24 * time.Hour), nil, "ACTIVE", effAt,
				}}}, nil
			default:
				return &stubRows{}, nil
			}
		},
	}

	repo, err := newRegistryRepo(db, ring, gamKEK)
	if err != nil {
		t.Fatalf("newRegistryRepo: %v", err)
	}

	refDate := domain.SimDateFromTimeUTC(effAt)
	if v, eraErr := repo.LoadAndVerifyEraAlive(context.Background(), groupID, ownerID, maleID, refDate); eraErr != nil || !v.Eligible {
		t.Fatalf("LoadAndVerifyEraAlive: v=%+v err=%v", v, eraErr)
	}

	npcOwnerDB := *db
	npcOwnerDB.queryRowFn = func(ctx context.Context, sql string, args ...any) pgx.Row {
		if strings.Contains(sql, "FROM character_registry.characters") && len(args) > 0 {
			if u, ok := args[0].(uuid.UUID); ok && u == maleID {
				return stubRow{vals: []any{
					maleID, nil, nil, "SYSTEM_SEED", maleNameEnc,
					"MALE", "A+", "ALIVE", "LIVE_SIMULATING",
					nil, nil, &maleDOB, nil, nil, &hMale, &wMale,
				}}
			}
		}
		return db.queryRowFn(ctx, sql, args...)
	}
	npcRepo, npcInitErr := newRegistryRepo(&npcOwnerDB, ring, gamKEK)
	if npcInitErr != nil {
		t.Fatalf("newRegistryRepo(npcRepo): %v", npcInitErr)
	}
	if v, npcErr := npcRepo.LoadAndVerifyUnownedNPC(context.Background(), groupID, maleID, refDate, &ownerID, false, 18); npcErr != nil || v.Eligible {
		t.Fatalf("expected CLAIMANT_ALREADY_HAS_ERA_ALIVE_PC when user owns femaleID, got v=%+v err=%v", v, npcErr)
	}

	list, cursor, hasMore, err := repo.ListOwnedCharacters(context.Background(), ownerID, &refDate, &groupID, true, "", 1)
	if err != nil || len(list) != 1 || !hasMore || cursor == "" {
		t.Fatalf("ListOwnedCharacters: len=%d cursor=%q hasMore=%v err=%v", len(list), cursor, hasMore, err)
	}

	winRes, err := repo.ValidateFemaleWindowLocked(context.Background(), ValidateFemaleWindowParams{
		MotherID: femaleID, GroupID: &groupID, CandidateConceptionSim: effAt,
		ProjectedBirthDate: domain.SimDate{Year: 1956, Month: 3, Day: 1}, ProjectedRecoveryEndSim: effAt.Add(320 * 24 * time.Hour),
	})
	if err != nil || !winRes.Eligible {
		t.Fatalf("ValidateFemaleWindowLocked: res=%+v err=%v", winRes, err)
	}

	pairRes, err := repo.ValidateSimulationPairLocked(context.Background(), ValidatePairParams{
		Actor: domain.Actor{UserID: ownerID, Role: domain.RoleGameMaster},
		Scope: domain.SimulationScopeGroup, GroupID: &groupID,
		MaleCharacterID: maleID, FemaleCharacterID: femaleID,
		SimulatedAtSim: effAt, Protection: domain.EncounterProtectionNone,
	}, ds)
	if err != nil || !pairRes.Valid {
		t.Fatalf("ValidateSimulationPairLocked: res=%+v err=%v", pairRes, err)
	}

	pairInputs, err := repo.LoadDesireEvaluationPair(context.Background(), LoadStateParams{
		CharacterID: maleID, AtSim: effAt, GroupID: &groupID,
	}, &femaleID)
	if err != nil {
		t.Fatalf("LoadDesireEvaluationPair: %v", err)
	}
	if pairInputs.Partner == nil {
		t.Fatal("LoadDesireEvaluationPair: expected non-nil Partner")
	}
}

func TestMutationsOwnershipAndGDPRRepoWithStubDB(t *testing.T) {
	t.Parallel()

	ring, gamKEK := testKeyRingAndKEKs(t)
	groupID := mustUnitUUID(t)
	ownerID := mustUnitUUID(t)
	coParentID := mustUnitUUID(t)
	charID := mustUnitUUID(t)
	agrID := mustUnitUUID(t)
	xferID := mustUnitUUID(t)
	now := time.Date(1955, 6, 1, 14, 0, 0, 0, time.UTC)
	dob := time.Date(1930, 1, 1, 0, 0, 0, 0, time.UTC)
	pub := time.Date(1944, 1, 1, 0, 0, 0, 0, time.UTC)
	hVal, wVal := float32(168), float32(62)

	nameEnc := mustSealUnit(t, ring, crypto.ColumnAAD(schemaName, "characters", "name_enc", charID.String()), []byte("Clara"))
	noteEnc := mustSealUnit(t, ring, crypto.ColumnAAD(schemaName, "character_transfers", "note_enc", xferID.String()), []byte("Own transfer note"))
	femRiskEnc := mustSealUnit(t, ring, crypto.ColumnAAD(schemaName, "character_breast_profiles", "breast_cancer_genetic_risk_enc", charID.String()), []byte("1.0"))

	unownedMode := false
	db := &stubDB{
		execFn: func(_ context.Context, _ string, _ ...any) (pgconn.CommandTag, error) {
			return pgconn.NewCommandTag("UPDATE 2"), nil
		},
		queryRowFn: func(_ context.Context, sql string, _ ...any) pgx.Row {
			switch {
			case strings.Contains(sql, "UPDATE character_registry.characters") && strings.Contains(sql, "RETURNING OLD.owner_user_id"):
				return stubRow{vals: []any{(*uuid.UUID)(nil), &ownerID}}
			case strings.Contains(sql, "UPDATE character_registry.npc_ownership_claims") && strings.Contains(sql, "RETURNING id"):
				return stubRow{err: pgx.ErrNoRows}
			case strings.Contains(sql, "UPDATE character_registry.character_medical_drugs"):
				return stubRow{vals: []any{now.Add(-24 * time.Hour), &now}}
			case strings.Contains(sql, "FROM character_registry.characters"):
				var ownPtr *uuid.UUID
				if !unownedMode {
					ownPtr = &ownerID
				}
				return stubRow{vals: []any{
					charID, ownPtr, &groupID, "SYSTEM_SEED", nameEnc,
					"FEMALE", "O+", "ALIVE", "LIVE_SIMULATING",
					nil, nil, &dob, nil, nil, &hVal, &wVal,
				}}
			case strings.Contains(sql, "SELECT group_id, simulation_mode"):
				return stubRow{vals: []any{groupID, "LIVE_PRIMARY"}}
			case strings.Contains(sql, "FROM character_registry.group_character_participations"):
				return stubRow{vals: []any{groupID}}
			case strings.Contains(sql, "SELECT rh_sensitized") && !strings.Contains(sql, "date_of_first_menstruation"):
				return stubRow{vals: []any{false}}
			case strings.Contains(sql, "FROM character_registry.weight_adjustments"),
				strings.Contains(sql, "FROM character_registry.health_adjustments"):
				return stubRow{err: pgx.ErrNoRows}
			case strings.Contains(sql, "FROM character_registry.character_health_profiles"):
				return stubRow{vals: []any{
					"HEALTHY_NORMAL", float32(62), "NORMAL", int32(115), int32(75),
					"NORMAL", float32(42), "NORMAL", "NORMAL", "GOOD", "LOW", now,
				}}
			case strings.Contains(sql, "FROM character_registry.character_female_reproductive_profiles"):
				return stubRow{vals: []any{false, &pub, &pub, "REPRODUCTIVE", nil, true, float32(80), now}}
			case strings.Contains(sql, "FROM character_registry.character_breast_profiles"):
				return stubRow{vals: []any{float32(0.5), float32(1.0), float32(0.6), femRiskEnc, float32(420), "MEDIUM", "YOUTHFUL_FIRM", int32(80), float32(0), "NONE", int32(0), "1.0.0", now}}
			case strings.Contains(sql, "FROM character_registry.medical_drug_catalog"):
				return stubRow{vals: []any{"FEMALE"}}
			case strings.Contains(sql, "EXISTS") && strings.Contains(sql, "ownership_agreements"):
				return stubRow{vals: []any{false}}
			case strings.Contains(sql, "FROM character_registry.ownership_agreements oa"):
				return stubRow{vals: []any{agrID, charID, &groupID, &ownerID, &coParentID, &ownerID, "PENDING", nil, &now, now, nil}}
			case strings.Contains(sql, "INSERT INTO character_registry.character_attribute_history"):
				return stubRow{vals: []any{now}}
			default:
				return stubRow{err: pgx.ErrNoRows}
			}
		},
		queryFn: func(_ context.Context, sql string, _ ...any) (pgx.Rows, error) {
			switch {
			case strings.Contains(sql, "UPDATE character_registry.character_transfers"):
				return &stubRows{data: [][]any{{xferID, charID, &groupID}}}, nil
			case strings.Contains(sql, "FROM character_registry.ownership_agreements oa"):
				return &stubRows{data: [][]any{{agrID, charID, &groupID, &ownerID, &coParentID, &ownerID, "PENDING", nil, &now, now, nil}}}, nil
			case strings.Contains(sql, "FROM character_registry.ownership_agreements"):
				return &stubRows{data: [][]any{{agrID, charID, &ownerID, &coParentID, ownerID, "PENDING", now, nil}}}, nil
			case strings.Contains(sql, "FROM character_registry.characters") && strings.Contains(sql, "name_enc"):
				return &stubRows{data: [][]any{{charID, nameEnc, "FEMALE", "O+", "SYSTEM_SEED", "ALIVE", "LIVE_SIMULATING", &dob, nil, &groupID, now}}}, nil
			case strings.Contains(sql, "FROM character_registry.npc_ownership_claims"):
				return &stubRows{data: [][]any{{mustUnitUUID(t), charID, groupID, now, "CLAIMED", now}}}, nil
			case strings.Contains(sql, "FROM character_registry.character_transfers"):
				return &stubRows{data: [][]any{{xferID, charID, "GIFT", "IN_GROUP", &groupID, ownerID, coParentID, ownerID, "COMPLETED", nil, int32(0), now, &now, true, noteEnc, now}}}, nil
			case strings.Contains(sql, "FROM character_registry.group_character_participations"):
				return &stubRows{data: [][]any{{mustUnitUUID(t), groupID, charID, "PLAYER_CHARACTER", "LIVE_PRIMARY", now, nil, "ACTIVE"}}}, nil
			default:
				return &stubRows{}, nil
			}
		},
	}

	repo, err := newRegistryRepo(db, ring, gamKEK)
	if err != nil {
		t.Fatalf("newRegistryRepo: %v", err)
	}

	gmActor := domain.Actor{UserID: ownerID, Role: domain.RoleGameMaster}
	if res, wtErr := repo.ApplyWeightAdjustment(context.Background(), ApplyWeightParams{
		Actor: gmActor, GroupID: groupID, CharacterID: charID, NewWeightKG: 64.0, Reason: "Nutrition balance",
		AtSim: now, Policy: domain.DefaultWeightAdjustmentConfig(), ServiceVersion: "0.2.0",
		WeightEventBuilder: func(_, _ uuid.UUID, _ float32, _ time.Time) (*domain.OutboxEvent, error) {
			return &domain.OutboxEvent{Subject: "character.weight.updated", Payload: []byte("w")}, nil
		},
	}); wtErr != nil || res.WeightKG != 64.0 {
		t.Fatalf("ApplyWeightAdjustment: res=%+v err=%v", res, wtErr)
	}

	if _, hErr := repo.ApplyHealthAdjustment(context.Background(), ApplyHealthParams{
		Actor: gmActor, GroupID: groupID, CharacterID: charID, IndicatorCode: domain.HealthIndicatorVaginismus,
		NewValue: "false", Reason: "Clinical therapy", AtSim: now, Policy: domain.DefaultHealthAdjustmentConfig(), ServiceVersion: "0.2.0",
		HealthEventBuilder: func(_, _ uuid.UUID, _ domain.HealthIndicatorCode, _ time.Time) (*domain.OutboxEvent, error) {
			return &domain.OutboxEvent{Subject: "character.health.updated", Payload: []byte("h")}, nil
		},
	}); hErr != nil {
		t.Fatalf("ApplyHealthAdjustment(vaginismus): %v", hErr)
	}

	for _, ind := range []struct {
		code domain.HealthIndicatorCode
		val  string
	}{
		{domain.HealthIndicatorHeart, "HEALTHY_SPORTY"},
		{domain.HealthIndicatorMuscle, "SPORTY"},
		{domain.HealthIndicatorRespiratory, "ATHLETIC"},
		{domain.HealthIndicatorMetabolic, "OPTIMAL"},
		{domain.HealthIndicatorImmune, "ROBUST"},
		{domain.HealthIndicatorSleep, "OPTIMAL"},
		{domain.HealthIndicatorStress, "MODERATE"},
	} {
		if _, indErr := repo.ApplyHealthAdjustment(context.Background(), ApplyHealthParams{
			Actor: domain.Actor{UserID: ownerID, Role: domain.RolePlayer}, GroupID: groupID, CharacterID: charID,
			IndicatorCode: ind.code, NewValue: ind.val, Reason: "Lifestyle training update",
			AtSim: now, Policy: domain.DefaultHealthAdjustmentConfig(), ServiceVersion: "0.2.0",
		}); indErr != nil {
			t.Fatalf("ApplyHealthAdjustment(%s): %v", ind.code, indErr)
		}
	}

	if _, tOnErr := repo.ToggleMedicalDrug(context.Background(), ToggleDrugParams{
		Actor: domain.Actor{UserID: ownerID, Role: domain.RolePlayer}, GroupID: &groupID, CharacterID: charID,
		DrugCode: domain.MedicalDrugContraceptionPill, Active: true, AtSim: now, ServiceVersion: "0.2.0",
		DrugEventBuilder: func(_ *uuid.UUID, _ uuid.UUID, _ domain.MedicalDrugCode, _ bool, _ time.Time) (*domain.OutboxEvent, error) {
			return &domain.OutboxEvent{Subject: "character.medication.updated", Payload: []byte("m")}, nil
		},
	}); tOnErr != nil {
		t.Fatalf("ToggleMedicalDrug(on): %v", tOnErr)
	}
	if _, tOffErr := repo.ToggleMedicalDrug(context.Background(), ToggleDrugParams{
		Actor: domain.Actor{UserID: ownerID, Role: domain.RolePlayer}, GroupID: &groupID, CharacterID: charID,
		DrugCode: domain.MedicalDrugContraceptionPill, Active: false, AtSim: now, ServiceVersion: "0.2.0",
	}); tOffErr != nil {
		t.Fatalf("ToggleMedicalDrug(off): %v", tOffErr)
	}

	// ClaimUnownedNPC: reject already owned, queue PENDING_GM_APPROVAL when required, then succeed when unowned.
	if _, ownErr := repo.ClaimUnownedNPC(context.Background(), ClaimNPCParams{
		ClaimantUserID: ownerID, TargetGroupID: groupID, CharacterID: charID,
		ReferenceSimDate: domain.SimDateFromTimeUTC(now), Policy: domain.DefaultNPCOwnershipClaimConfig(), Now: now,
	}); !errors.Is(ownErr, domain.ErrConflict) {
		t.Fatalf("expected ErrConflict for owned character, got %v", ownErr)
	}

	unownedMode = true
	if res, pErr := repo.ClaimUnownedNPC(context.Background(), ClaimNPCParams{
		ClaimantUserID: ownerID, TargetGroupID: groupID, CharacterID: charID,
		ReferenceSimDate: domain.SimDateFromTimeUTC(now), RequiresGMApproval: true,
		Policy: domain.DefaultNPCOwnershipClaimConfig(), Now: now,
	}); pErr != nil || res.ClaimStatus != "PENDING_GM_APPROVAL" {
		t.Fatalf("ClaimUnownedNPC(pending): res=%+v err=%v", res, pErr)
	}
	if res, cErr := repo.ClaimUnownedNPC(context.Background(), ClaimNPCParams{
		ClaimantUserID: ownerID, TargetGroupID: groupID, CharacterID: charID,
		ReferenceSimDate: domain.SimDateFromTimeUTC(now), Policy: domain.DefaultNPCOwnershipClaimConfig(), Now: now,
		ClaimEventBuilder: func(_, _, _, _ uuid.UUID, _ bool, _ time.Time) (*domain.OutboxEvent, error) {
			return &domain.OutboxEvent{Subject: "character.ownership.claimed", Payload: []byte("c")}, nil
		},
	}); cErr != nil || res.ClaimStatus != "CLAIMED" {
		t.Fatalf("ClaimUnownedNPC(unowned): res=%+v err=%v", res, cErr)
	}

	// Test ResolveOwnershipAgreement partial consent (proposed_owner switch resets other), contest, and final AGREED.
	if res, a1Err := repo.ResolveOwnershipAgreement(context.Background(), ResolveAgreementParams{
		Actor: domain.Actor{UserID: ownerID, Role: domain.RolePlayer}, AgreementID: agrID, Accept: true,
		ProposedOwnerUserID: &coParentID, Now: now,
	}); a1Err != nil || res.Agreement.Status != domain.AgreementStatusPending || res.Agreement.FatherOwnerAccepted {
		t.Fatalf("ResolveOwnershipAgreement(partial reset): res=%+v err=%v", res, a1Err)
	}
	if res, a2Err := repo.ResolveOwnershipAgreement(context.Background(), ResolveAgreementParams{
		Actor: domain.Actor{UserID: ownerID, Role: domain.RolePlayer}, AgreementID: agrID, Accept: false, Now: now,
	}); a2Err != nil || res.Agreement.Status != domain.AgreementStatusContested {
		t.Fatalf("ResolveOwnershipAgreement(contest): res=%+v err=%v", res, a2Err)
	}
	if res, a3Err := repo.ResolveOwnershipAgreement(context.Background(), ResolveAgreementParams{
		Actor: domain.Actor{UserID: ownerID, Role: domain.RolePlayer}, AgreementID: agrID, Accept: true, Now: now,
		AgreedEventBuilder: func(_, _, _ uuid.UUID, _ *uuid.UUID, _ time.Time) (*domain.OutboxEvent, error) {
			return &domain.OutboxEvent{Subject: "character.ownership.agreed", Payload: []byte("a")}, nil
		},
	}); a3Err != nil || res.Agreement.Status != domain.AgreementStatusAgreed {
		t.Fatalf("ResolveOwnershipAgreement: res=%+v err=%v", res, a3Err)
	}

	if agrs, _, _, lErr := repo.ListOwnershipAgreements(context.Background(), ownerID, nil, "", 10); lErr != nil || len(agrs) != 1 {
		t.Fatalf("ListOwnershipAgreements: len=%d err=%v", len(agrs), lErr)
	}

	exp, err := repo.CollectUserDataExport(context.Background(), ownerID, now)
	if err != nil || !exp.HasData() || exp.Transfers[0].InitiatorNote != "Own transfer note" {
		t.Fatalf("CollectUserDataExport: exp=%+v err=%v", exp, err)
	}

	erasureRes, err := repo.ApplyUserErasure(context.Background(), ownerID, now, func(ref CancelledTransferRef) (*domain.OutboxEvent, error) {
		return &domain.OutboxEvent{Subject: "character.transfer.cancelled", Payload: []byte(ref.TransferID.String())}, nil
	})
	if err != nil || erasureRes.DetachedCharacterCount != 2 || erasureRes.CancelledPendingTransfers != 1 {
		t.Fatalf("ApplyUserErasure: res=%+v err=%v", erasureRes, err)
	}
}

func mustSealUnit(t *testing.T, ring *crypto.KeyRing, aad crypto.AAD, plain []byte) []byte {
	t.Helper()
	ct, err := ring.Seal(context.Background(), aad, plain)
	if err != nil {
		t.Fatalf("ring.Seal: %v", err)
	}
	return ct
}
