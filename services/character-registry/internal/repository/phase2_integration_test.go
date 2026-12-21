// SPDX-License-Identifier: BSD-3-Clause

//go:build integration

package repository_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/nats-io/nats.go/jetstream"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"

	sharedcfg "github.com/ladrost/princesspink/libs/config"
	"github.com/ladrost/princesspink/libs/crypto"
	commonv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/common/v1"
	useradminv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/useradmin/v1"
	"github.com/ladrost/princesspink/libs/uuid"
	svccfg "github.com/ladrost/princesspink/services/character-registry/internal/config"
	"github.com/ladrost/princesspink/services/character-registry/internal/domain"
	"github.com/ladrost/princesspink/services/character-registry/internal/outbox"
	"github.com/ladrost/princesspink/services/character-registry/internal/refdata"
	"github.com/ladrost/princesspink/services/character-registry/internal/repository"
	"github.com/ladrost/princesspink/services/character-registry/internal/service"
)

type integrationEnv struct {
	pgHost    string
	pgPort    int
	natsURL   string
	superPass string
	migPass   string
	appPass   string
	regEncCfg sharedcfg.EncryptionConfig
	gamEncCfg sharedcfg.EncryptionConfig
}

func startIntegrationEnv(ctx context.Context, t *testing.T) integrationEnv {
	t.Helper()
	superPass := randHexSecret(t, 16)
	migPass := randHexSecret(t, 16)
	appPass := randHexSecret(t, 16)

	pgHost, pgPort := startPostgres19(ctx, t, superPass)
	natsURL := startNATSJetStream(ctx, t)

	superPool := poolForRole(ctx, t, pgHost, pgPort, "postgres", superPass)
	t.Cleanup(superPool.Close)
	provisionCharacterRegistryRoles(ctx, t, superPool, migPass, appPass)

	return integrationEnv{
		pgHost:    pgHost,
		pgPort:    pgPort,
		natsURL:   natsURL,
		superPass: superPass,
		migPass:   migPass,
		appPass:   appPass,
		regEncCfg: sharedcfg.EncryptionConfig{KEK: sharedcfg.NewSecret(intRegKEK), AEADAlgorithm: sharedcfg.AEADAlgorithmAES256GCM, TLSRequirePQ: true},
		gamEncCfg: sharedcfg.EncryptionConfig{KEK: sharedcfg.NewSecret(intGametesKEK), AEADAlgorithm: sharedcfg.AEADAlgorithmAES256GCM, TLSRequirePQ: true},
	}
}

func openVerifiedAppRepo(ctx context.Context, t *testing.T, env integrationEnv) (*pgxpool.Pool, *crypto.KeyRing, *crypto.KEKPrivateKey, *repository.RegistryRepo) {
	t.Helper()
	appPool := poolForRole(ctx, t, env.pgHost, env.pgPort, "character_registry_app", env.appPass)
	t.Cleanup(appPool.Close)

	regKEK, err := repository.DeriveRegistryKEK(env.regEncCfg)
	if err != nil {
		t.Fatalf("DeriveRegistryKEK: %v", err)
	}
	gamKEK, err := repository.DeriveGametesKEK(env.gamEncCfg)
	if err != nil {
		t.Fatalf("DeriveGametesKEK: %v", err)
	}
	keyRing, err := repository.VerifyEncryptionReady(ctx, appPool, regKEK)
	if err != nil {
		t.Fatalf("VerifyEncryptionReady: %v", err)
	}
	t.Cleanup(keyRing.Zeroize)

	repo, err := repository.NewRegistryRepo(appPool, keyRing, gamKEK)
	if err != nil {
		t.Fatalf("NewRegistryRepo: %v", err)
	}
	return appPool, keyRing, gamKEK, repo
}

type integrationGdprAckRecorder struct {
	mu    sync.Mutex
	calls []struct {
		reqID  uuid.UUID
		userID uuid.UUID
	}
	done chan struct{}
}

func (r *integrationGdprAckRecorder) RecordErasureAck(_ context.Context, reqID, userID uuid.UUID, _ string, _ uuid.CorrelationID) error {
	r.mu.Lock()
	r.calls = append(r.calls, struct {
		reqID  uuid.UUID
		userID uuid.UUID
	}{reqID: reqID, userID: userID})
	r.mu.Unlock()
	select {
	case <-r.done:
	default:
		close(r.done)
	}
	return nil
}

func TestPhase2ValidatorsDesireOwnershipAndGDPRIntegration(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()

	env := startIntegrationEnv(ctx, t)
	natsURL := env.natsURL
	regEncCfg := env.regEncCfg

	migPool := poolForRole(ctx, t, env.pgHost, env.pgPort, "character_registry_migrator", env.migPass)
	defer migPool.Close()

	var err error
	if _, err = repository.Migrate(ctx, migPool, env.regEncCfg, env.gamEncCfg, nil); err != nil {
		t.Fatalf("Migrate: %v", err)
	}

	appPool, keyRing, _, repo := openVerifiedAppRepo(ctx, t, env)

	refDir := filepath.Join("..", "..", "..", "..", "data", "refdata")
	datasets, err := refdata.LoadAndVerify(
		ctx,
		filepath.Join(refDir, "manifest.json"),
		filepath.Join(refDir, "desire_reference_curves.sqlite"),
		filepath.Join(refDir, "mammary_reference_curves.sqlite"),
	)
	if err != nil {
		t.Fatalf("refdata.LoadAndVerify: %v", err)
	}

	svc, err := service.NewRegistryService(repo, datasets, nil, "0.2.0")
	if err != nil {
		t.Fatalf("NewRegistryService: %v", err)
	}

	user1 := mustIntUUIDv7(t)
	user2 := mustIntUUIDv7(t)
	gmID := mustIntUUIDv7(t)
	groupID := mustIntUUIDv7(t)
	soloGroupID := mustIntUUIDv7(t)
	maleID := mustIntUUIDv7(t)
	femaleID := mustIntUUIDv7(t)
	pillFemaleID := mustIntUUIDv7(t)
	npcID := mustIntUUIDv7(t)
	childID := mustIntUUIDv7(t)

	rawEggDEK, err := crypto.GenerateDEK()
	if err != nil {
		t.Fatalf("GenerateDEK: %v", err)
	}
	defer crypto.ZeroBytes(rawEggDEK)

	atSim := time.Date(1955, 6, 1, 14, 0, 0, 0, time.UTC)
	gmActor := domain.Actor{UserID: gmID, Role: domain.RoleGameMaster, MFAVerified: true}
	p1Actor := domain.Actor{UserID: user1, Role: domain.RolePlayer}
	p2Actor := domain.Actor{UserID: user2, Role: domain.RolePlayer}

	// Seed adult male & female owned by user1 + female with active pill + unowned NPC.
	if cErr := repo.CreateCharacter(ctx, repository.CreateCharacterParams{
		Identity: domain.CharacterIdentity{
			ID: maleID, OwnerUserID: &user1, CreationSource: domain.CreationSourceSystemSeed,
			Name: "Damon", Gender: domain.GenderMale, BloodType: domain.BloodTypeAPos,
			LifecycleState: domain.LifecycleAlive, LifeSimulationStatus: domain.LifeSimulationStatusLiveSimulating,
			DateOfBirth: &domain.SimDate{Year: 1930, Month: 1, Day: 1},
		},
		HealthProfile: &domain.HealthProfile{
			HeartHealth: "HEALTHY_NORMAL", WakingHeartRateBPM: 62, MuscleCondition: "NORMAL",
			BloodPressureSystolicMMHg: 118, BloodPressureDiastolicMMHg: 76, RespiratoryHealth: "NORMAL",
			VO2MaxMLKgMin: 42, MetabolicHealth: "NORMAL", ImmuneHealth: "NORMAL",
			SleepRecoveryQuality: "GOOD", StressLevel: "LOW", UpdatedAtSim: atSim,
		},
		Intercourse: &domain.IntercourseProfile{
			FertilityScore: 88, LibidoScore: 80, IntercourseStamina: 78,
			DesirePointsMax: 42, DesirePointsCurrent: 0, DesireGeneticTemperament: 1.0,
			LastDesireUpdatedAtSim: atSim, DesireCurveVersion: datasets.DesireVersion, UpdatedAtSim: atSim,
		},
		MaleProfile: &domain.MaleReproductiveProfile{
			DateOfFirstFertility: &domain.SimDate{Year: 1944, Month: 1, Day: 1},
			ErectionQuality:      85, EjaculationQuality: 88, RefractoryPeriodMinutes: 35,
			PreferredBreastSizeBand: domain.BreastSizeMedium, BreastPreferenceTolerance: 1.4,
			BreastVisualSalience: 0.85, UpdatedAtSim: atSim,
		},
	}); cErr != nil {
		t.Fatalf("CreateCharacter(male): %v", cErr)
	}

	hFem := float32(166)
	wFem := float32(60)
	if fErr := repo.CreateCharacter(ctx, repository.CreateCharacterParams{
		Identity: domain.CharacterIdentity{
			ID: femaleID, OwnerUserID: &user1, CreationSource: domain.CreationSourceSystemSeed,
			Name: "Serena", Gender: domain.GenderFemale, BloodType: domain.BloodTypeONeg,
			LifecycleState: domain.LifecycleAlive, LifeSimulationStatus: domain.LifeSimulationStatusLiveSimulating,
			DateOfBirth: &domain.SimDate{Year: 1931, Month: 1, Day: 1}, HeightCM: &hFem, WeightKG: &wFem,
		},
		HealthProfile: &domain.HealthProfile{
			HeartHealth: "HEALTHY_NORMAL", WakingHeartRateBPM: 64, MuscleCondition: "NORMAL",
			BloodPressureSystolicMMHg: 112, BloodPressureDiastolicMMHg: 72, RespiratoryHealth: "NORMAL",
			VO2MaxMLKgMin: 40, MetabolicHealth: "NORMAL", ImmuneHealth: "NORMAL",
			SleepRecoveryQuality: "GOOD", StressLevel: "LOW", UpdatedAtSim: atSim,
		},
		Intercourse: &domain.IntercourseProfile{
			FertilityScore: 86, LibidoScore: 76, IntercourseStamina: 80,
			DesirePointsMax: 34, DesirePointsCurrent: 22, DesireGeneticTemperament: 1.0,
			LastDesireUpdatedAtSim: atSim, DesireCurveVersion: datasets.DesireVersion, UpdatedAtSim: atSim,
		},
		FemaleProfile: &domain.FemaleReproductiveProfile{
			DateOfFirstMenstruation: &domain.SimDate{Year: 1944, Month: 1, Day: 1},
			DateOfFirstOvulation:    &domain.SimDate{Year: 1944, Month: 6, Day: 1},
			ClimacteriumState:       domain.ClimacteriumReproductive, LubricationQuality: 84, UpdatedAtSim: atSim,
		},
		BreastProfile: &domain.BreastProfile{
			BreastGeneticBaseline: 0.5, BreastTissueElasticityGene: 1.0, FibroglandularDensityGene: 0.6, BreastCancerGeneticRisk: 1.2,
			BreastVolumeML: 420, BreastSizeBand: domain.BreastSizeMedium, BreastAgeAppearanceStage: domain.BreastStageYouthfulFirm,
			BreastFirmnessIndex: 82, BreastAcheSeverity: domain.BreastAcheNone, MammaryCurveVersion: datasets.MammaryVersion, UpdatedAtSim: atSim,
		},
		EggReserveURI: fmt.Sprintf("egg_reserve_%s.sqlite.enc", femaleID), EggReserveRawDEK: rawEggDEK, InitialEggCount: 400,
	}); fErr != nil {
		t.Fatalf("CreateCharacter(female): %v", fErr)
	}

	if pErr := repo.CreateCharacter(ctx, repository.CreateCharacterParams{
		Identity: domain.CharacterIdentity{
			ID: pillFemaleID, OwnerUserID: &user2, CreationSource: domain.CreationSourceSystemSeed,
			Name: "Nora", Gender: domain.GenderFemale, BloodType: domain.BloodTypeBPos,
			LifecycleState: domain.LifecycleAlive, LifeSimulationStatus: domain.LifeSimulationStatusLiveSimulating,
			DateOfBirth: &domain.SimDate{Year: 1931, Month: 1, Day: 1}, HeightCM: &hFem, WeightKG: &wFem,
		},
		HealthProfile: &domain.HealthProfile{
			HeartHealth: "HEALTHY_NORMAL", WakingHeartRateBPM: 64, MuscleCondition: "NORMAL",
			BloodPressureSystolicMMHg: 112, BloodPressureDiastolicMMHg: 72, RespiratoryHealth: "NORMAL",
			VO2MaxMLKgMin: 40, MetabolicHealth: "NORMAL", ImmuneHealth: "NORMAL",
			SleepRecoveryQuality: "GOOD", StressLevel: "LOW", UpdatedAtSim: atSim,
		},
		Intercourse: &domain.IntercourseProfile{
			FertilityScore: 84, LibidoScore: 76, IntercourseStamina: 80,
			DesirePointsMax: 34, DesirePointsCurrent: 22, DesireGeneticTemperament: 1.0,
			LastDesireUpdatedAtSim: atSim, DesireCurveVersion: datasets.DesireVersion, UpdatedAtSim: atSim,
		},
		FemaleProfile: &domain.FemaleReproductiveProfile{
			DateOfFirstMenstruation: &domain.SimDate{Year: 1944, Month: 1, Day: 1},
			DateOfFirstOvulation:    &domain.SimDate{Year: 1944, Month: 6, Day: 1},
			ClimacteriumState:       domain.ClimacteriumReproductive, LubricationQuality: 84, UpdatedAtSim: atSim,
		},
		BreastProfile: &domain.BreastProfile{
			BreastGeneticBaseline: 0.5, BreastTissueElasticityGene: 1.0, FibroglandularDensityGene: 0.6, BreastCancerGeneticRisk: 1.0,
			BreastVolumeML: 420, BreastSizeBand: domain.BreastSizeMedium, BreastAgeAppearanceStage: domain.BreastStageYouthfulFirm,
			BreastFirmnessIndex: 82, BreastAcheSeverity: domain.BreastAcheNone, MammaryCurveVersion: datasets.MammaryVersion, UpdatedAtSim: atSim,
		},
		EggReserveURI: fmt.Sprintf("egg_reserve_%s.sqlite.enc", pillFemaleID), EggReserveRawDEK: rawEggDEK, InitialEggCount: 400,
	}); pErr != nil {
		t.Fatalf("CreateCharacter(pillFemale): %v", pErr)
	}

	if nErr := repo.CreateCharacter(ctx, repository.CreateCharacterParams{
		Identity: domain.CharacterIdentity{
			ID: npcID, OwnerUserID: nil, CreationSource: domain.CreationSourceSystemSeed,
			Name: "Gideon NPC", Gender: domain.GenderMale, BloodType: domain.BloodTypeOPos,
			LifecycleState: domain.LifecycleAlive, LifeSimulationStatus: domain.LifeSimulationStatusLiveSimulating,
			DateOfBirth: &domain.SimDate{Year: 1929, Month: 1, Day: 1},
		},
	}); nErr != nil {
		t.Fatalf("CreateCharacter(npc): %v", nErr)
	}

	// Join maleID & femaleID into groupID (ACTIVE LIVE_PRIMARY) + pillFemaleID into soloGroupID.
	for _, row := range []struct {
		gid uuid.UUID
		cid uuid.UUID
		uid uuid.UUID
	}{
		{groupID, maleID, user1},
		{groupID, femaleID, user1},
		{soloGroupID, pillFemaleID, user2},
	} {
		if _, insErr := appPool.Exec(ctx, `
			INSERT INTO character_registry.group_character_participations
				(group_id, character_id, participation_role, simulation_mode, activated_by_user_id, entry_sim_date, status)
			VALUES ($1, $2, 'PLAYER_CHARACTER', 'LIVE_PRIMARY', $3, $4, 'ACTIVE')
		`, row.gid, row.cid, row.uid, atSim.Add(-30*24*time.Hour)); insErr != nil {
			t.Fatalf("insert participation: %v", insErr)
		}
	}

	// 1. Toggle VIAGRA on maleID while DP == 0 -> ValidateSimulationPairAndTimelines MUST reject MALE_NO_ERECTION_ZERO_DESIRE!
	if _, vErr := svc.ToggleMedicalDrug(ctx, service.ToggleDrugCommand{
		Actor: p1Actor, GroupID: &groupID, CharacterID: maleID, DrugCode: domain.MedicalDrugViagra, Active: true, AtSim: atSim,
	}); vErr != nil {
		t.Fatalf("ToggleMedicalDrug(VIAGRA): %v", vErr)
	}
	pairZeroDP, err := svc.ValidateSimulationPairAndTimelines(ctx, service.ValidateSimulationPairCommand{
		Actor: gmActor, Scope: domain.SimulationScopeGroup, GroupID: &groupID,
		MaleCharacterID: maleID, FemaleCharacterID: femaleID, SimulatedAtSim: atSim,
	})
	if err != nil {
		t.Fatalf("ValidateSimulationPairAndTimelines(0 DP): %v", err)
	}
	if pairZeroDP.Valid || pairZeroDP.DenialCode != "MALE_NO_ERECTION_ZERO_DESIRE" {
		t.Fatalf("expected MALE_NO_ERECTION_ZERO_DESIRE despite VIAGRA + liked affinity, got %+v", pairZeroDP)
	}

	// Toggle CONTRACEPTION_PILL on pillFemaleID -> Gate 3 rejects conception! Verify male CONTRACEPTION_PILL rejected!
	if _, err = svc.ToggleMedicalDrug(ctx, service.ToggleDrugCommand{
		Actor: p2Actor, GroupID: &soloGroupID, CharacterID: pillFemaleID, DrugCode: domain.MedicalDrugContraceptionPill, Active: true, AtSim: atSim,
	}); err != nil {
		t.Fatalf("ToggleMedicalDrug(CONTRACEPTION_PILL): %v", err)
	}
	if _, err = svc.ToggleMedicalDrug(ctx, service.ToggleDrugCommand{
		Actor: p1Actor, GroupID: &groupID, CharacterID: maleID, DrugCode: domain.MedicalDrugContraceptionPill, Active: true, AtSim: atSim.Add(time.Minute),
	}); !errors.Is(err, domain.ErrFailedPrecondition) {
		t.Fatalf("expected ErrFailedPrecondition for male CONTRACEPTION_PILL, got %v", err)
	}

	// Audited GM weight + health adjustment in LIVE_PRIMARY.
	if wtRes, wtErr := svc.ApplyWeightAdjustment(ctx, service.ApplyWeightCommand{
		Actor: gmActor, GroupID: groupID, CharacterID: femaleID, NewWeightKG: 62.5, Reason: "Healthy nutrition restoration", AtSim: atSim,
	}); wtErr != nil || wtRes.WeightKG != 62.5 {
		t.Fatalf("ApplyWeightAdjustment: res=%+v err=%v", wtRes, wtErr)
	}
	if _, err = svc.ApplyHealthAdjustment(ctx, service.ApplyHealthCommand{
		Actor: p1Actor, GroupID: groupID, CharacterID: femaleID, IndicatorCode: domain.HealthIndicatorHeart,
		NewValue: "HEALTHY_SPORTY", Reason: "Daily outdoor aerobic exercise", AtSim: atSim.Add(time.Minute),
	}); err != nil {
		t.Fatalf("ApplyHealthAdjustment: %v", err)
	}

	// 2. Verify ValidateFemaleBiologicalWindow Gate 3 (both immutable atSim and LIVE atSim+1m) + Gate 5 (forward collision) + Gate 6 (0 eggs).
	g3ImmRes, err := svc.ValidateFemaleBiologicalWindow(ctx, service.ValidateFemaleWindowCommand{
		MotherID: pillFemaleID, GroupID: &soloGroupID, CandidateConceptionSim: atSim,
		ProjectedBirthDate: domain.SimDate{Year: 1956, Month: 3, Day: 1}, ProjectedRecoveryEndSim: atSim.Add(320 * 24 * time.Hour),
	})
	if err != nil || g3ImmRes.Eligible || g3ImmRes.DenialCode != "FEMALE_CONTRACEPTION_PILL_IMMUTABLE_BLOCK" {
		t.Fatalf("expected Gate 3 FEMALE_CONTRACEPTION_PILL_IMMUTABLE_BLOCK at simulated_until_sim, got res=%+v err=%v", g3ImmRes, err)
	}
	g3LiveRes, err := svc.ValidateFemaleBiologicalWindow(ctx, service.ValidateFemaleWindowCommand{
		MotherID: pillFemaleID, GroupID: &soloGroupID, CandidateConceptionSim: atSim.Add(time.Minute),
		ProjectedBirthDate: domain.SimDate{Year: 1956, Month: 3, Day: 1}, ProjectedRecoveryEndSim: atSim.Add(320 * 24 * time.Hour),
	})
	if err != nil || g3LiveRes.Eligible || g3LiveRes.DenialCode != "FEMALE_ACTIVE_CONTRACEPTION_PILL" {
		t.Fatalf("expected Gate 3 FEMALE_ACTIVE_CONTRACEPTION_PILL in live frontier, got res=%+v err=%v", g3LiveRes, err)
	}

	// Record future pregnancy + simulation_run for femaleID -> Gate 5 blocks earlier overlapping window!
	simRunID := mustIntUUIDv7(t)
	futPregID := mustIntUUIDv7(t)
	futStart := atSim.Add(150 * 24 * time.Hour)
	if _, err = appPool.Exec(ctx, `
		INSERT INTO character_registry.simulation_runs
			(id, scope, group_id, initiated_by_user_id, actor_role, male_character_id, female_character_id, simulated_at_sim, outcome, prng_seed_enc, service_version)
		VALUES ($1, 'GROUP', $2, $3, 'GAME_MASTER', $4, $5, $6, 'CONCEIVED', $7, '0.2.0')
	`, simRunID, groupID, gmID, maleID, femaleID, futStart, []byte("seed")); err != nil {
		t.Fatalf("insert future sim run: %v", err)
	}
	if err = repo.CreateCharacter(ctx, repository.CreateCharacterParams{
		Identity: domain.CharacterIdentity{
			ID: childID, OriginGroupID: &groupID, CreationSource: domain.CreationSourceConception,
			Name: "Lineage Heir", Gender: domain.GenderFemale, BloodType: domain.BloodTypeAPos,
			LifecycleState: domain.LifecycleAlive, LifeSimulationStatus: domain.LifeSimulationStatusLiveSimulating,
			ConceivedAtSim: &futStart, DateOfBirth: &domain.SimDate{Year: 1956, Month: 7, Day: 1},
			MotherID: &femaleID, FatherID: &maleID,
		},
	}); err != nil {
		t.Fatalf("CreateCharacter(child): %v", err)
	}
	if _, err = appPool.Exec(ctx, `
		INSERT INTO character_registry.pregnancies (
			id, child_character_id, mother_id, group_id, simulation_run_id,
			outcome, is_clinically_recognized, risk_band, contributing_factors_enc,
			started_at_sim, resolved_at_sim, recovery_end_sim, is_reappearance_pregnancy, service_version
		)
		VALUES ($1, $2, $3, $4, $5, 'LIVE_BIRTH', true, 'LOW', $6, $7, $8, $9, false, '0.2.0')
	`, futPregID, childID, femaleID, groupID, simRunID, []byte("enc"), futStart, futStart.Add(270*24*time.Hour), futStart.Add(312*24*time.Hour)); err != nil {
		t.Fatalf("insert future pregnancy: %v", err)
	}

	simAtLate := atSim.Add(2 * time.Minute)
	g5Res, err := svc.ValidateFemaleBiologicalWindow(ctx, service.ValidateFemaleWindowCommand{
		MotherID: femaleID, GroupID: &groupID, CandidateConceptionSim: simAtLate,
		ProjectedBirthDate: domain.SimDate{Year: 1956, Month: 3, Day: 1}, ProjectedRecoveryEndSim: simAtLate.Add(320 * 24 * time.Hour),
	})
	if err != nil || g5Res.Eligible || g5Res.DenialCode != "FEMALE_FORWARD_PREGNANCY_COLLISION" {
		t.Fatalf("expected Gate 5 FEMALE_FORWARD_PREGNANCY_COLLISION, got res=%+v err=%v", g5Res, err)
	}

	// Gate 4: candidate inside existing recorded pregnancy window -> FEMALE_PREGNANCY_OR_RECOVERY_OVERLAP.
	inPregSim := futStart.Add(30 * 24 * time.Hour)
	g4Res, err := svc.ValidateFemaleBiologicalWindow(ctx, service.ValidateFemaleWindowCommand{
		MotherID: femaleID, GroupID: &groupID, CandidateConceptionSim: inPregSim,
		ProjectedBirthDate: domain.SimDate{Year: 1957, Month: 4, Day: 1}, ProjectedRecoveryEndSim: inPregSim.Add(320 * 24 * time.Hour),
	})
	if err != nil || g4Res.Eligible || g4Res.DenialCode != "FEMALE_PREGNANCY_OR_RECOVERY_OVERLAP" {
		t.Fatalf("expected Gate 4 FEMALE_PREGNANCY_OR_RECOVERY_OVERLAP, got res=%+v err=%v", g4Res, err)
	}

	// Gate 1, Gate 2, Gate 6 against dedicated PostgreSQL rows so all 6 gates are proven against real PG 19+.
	g1ID := mustIntUUIDv7(t)
	g2ID := mustIntUUIDv7(t)
	g6ID := mustIntUUIDv7(t)
	dodAfterSim := domain.SimDate{Year: 1956, Month: 1, Day: 1}
	climNow := domain.SimDateFromTimeUTC(simAtLate)
	for _, spec := range []struct {
		id        uuid.UUID
		name      string
		dod       *domain.SimDate
		climState domain.ClimacteriumState
		climDate  *domain.SimDate
		eggCount  int
		wantCode  string
	}{
		{g1ID, "Gate1", &dodAfterSim, domain.ClimacteriumReproductive, nil, 100, "FEMALE_NOT_ALIVE_OR_DELIVERY_AFTER_DEATH"},
		{g2ID, "Gate2", nil, domain.ClimacteriumClimacteric, &climNow, 100, "FEMALE_OUTSIDE_OVULATORY_SPAN_OR_INFERTILE"},
		{g6ID, "Gate6", nil, domain.ClimacteriumReproductive, nil, 0, "FEMALE_EGG_RESERVE_DEPLETED"},
	} {
		if err = repo.CreateCharacter(ctx, repository.CreateCharacterParams{
			Identity: domain.CharacterIdentity{
				ID: spec.id, OwnerUserID: &user2, CreationSource: domain.CreationSourceSystemSeed,
				Name: spec.name, Gender: domain.GenderFemale, BloodType: domain.BloodTypeONeg,
				LifecycleState: domain.LifecycleAlive, LifeSimulationStatus: domain.LifeSimulationStatusCompleted,
				DateOfBirth: &domain.SimDate{Year: 1925, Month: 1, Day: 1}, DateOfDeath: spec.dod,
			},
			Intercourse: &domain.IntercourseProfile{
				FertilityScore: 80, LibidoScore: 70, IntercourseStamina: 75,
				DesirePointsMax: 32, DesirePointsCurrent: 20, DesireGeneticTemperament: 1.0,
				LastDesireUpdatedAtSim: simAtLate, DesireCurveVersion: datasets.DesireVersion, UpdatedAtSim: simAtLate,
			},
			FemaleProfile: &domain.FemaleReproductiveProfile{
				DateOfFirstMenstruation: &domain.SimDate{Year: 1938, Month: 1, Day: 1},
				DateOfFirstOvulation:    &domain.SimDate{Year: 1938, Month: 6, Day: 1},
				ClimacteriumDate:        spec.climDate, ClimacteriumState: spec.climState,
				LubricationQuality: 80, UpdatedAtSim: simAtLate,
			},
			EggReserveURI: fmt.Sprintf("egg_reserve_%s.sqlite.enc", spec.id), EggReserveRawDEK: rawEggDEK, InitialEggCount: spec.eggCount,
		}); err != nil {
			t.Fatalf("CreateCharacter(%s): %v", spec.name, err)
		}
		gRes, gErr := svc.ValidateFemaleBiologicalWindow(ctx, service.ValidateFemaleWindowCommand{
			MotherID: spec.id, CandidateConceptionSim: simAtLate,
			ProjectedBirthDate: domain.SimDate{Year: 1956, Month: 3, Day: 1}, ProjectedRecoveryEndSim: simAtLate.Add(320 * 24 * time.Hour),
		})
		if gErr != nil || gRes.Eligible || gRes.DenialCode != spec.wantCode {
			t.Fatalf("%s expected denial %s, got res=%+v err=%v", spec.name, spec.wantCode, gRes, gErr)
		}
	}

	// Prove active refractory lockout blocks male willingness/erection even when DP > 0 + VIAGRA!
	if _, err = appPool.Exec(ctx, `
		UPDATE character_registry.character_intercourse_profiles
		SET desire_points_current = 24
		WHERE character_id = $1
	`, maleID); err != nil {
		t.Fatalf("set male DP=24: %v", err)
	}
	if _, err = appPool.Exec(ctx, `
		UPDATE character_registry.character_male_reproductive_profiles
		SET desire_refractory_until_sim = $2
		WHERE character_id = $1
	`, maleID, simAtLate.Add(20*time.Minute)); err != nil {
		t.Fatalf("set male refractory: %v", err)
	}
	refLock, err := svc.ValidateSimulationPairAndTimelines(ctx, service.ValidateSimulationPairCommand{
		Actor: gmActor, Scope: domain.SimulationScopeGroup, GroupID: &groupID,
		MaleCharacterID: maleID, FemaleCharacterID: femaleID, SimulatedAtSim: simAtLate,
	})
	if err != nil {
		t.Fatalf("ValidateSimulationPairAndTimelines(refractory): %v", err)
	}
	if refLock.Valid || refLock.DenialCode != "MALE_REFRACTORY_LOCKOUT" {
		t.Fatalf("expected MALE_REFRACTORY_LOCKOUT under DP>0 + VIAGRA, got %+v", refLock)
	}
	if _, err = appPool.Exec(ctx, `
		UPDATE character_registry.character_male_reproductive_profiles
		SET desire_refractory_until_sim = NULL
		WHERE character_id = $1
	`, maleID); err != nil {
		t.Fatalf("clear male refractory: %v", err)
	}

	// Close groupID participations so characters leave active Group, then verify PLAYER_STANDALONE rejects timeline overlap!
	if _, err = appPool.Exec(ctx, `
		UPDATE character_registry.group_character_participations
		SET status = 'ENDED', exit_sim_date = $2
		WHERE group_id = $1
	`, groupID, atSim.Add(20*24*time.Hour)); err != nil {
		t.Fatalf("end group participations: %v", err)
	}
	if _, err = appPool.Exec(ctx, `
		UPDATE character_registry.character_intercourse_profiles
		SET desire_points_current = 24
		WHERE character_id = $1
	`, maleID); err != nil {
		t.Fatalf("refresh male DP: %v", err)
	}

	standaloneOverlap, err := svc.ValidateSimulationPairAndTimelines(ctx, service.ValidateSimulationPairCommand{
		Actor: p1Actor, Scope: domain.SimulationScopePlayerStandalone,
		MaleCharacterID: maleID, FemaleCharacterID: femaleID, SimulatedAtSim: simAtLate,
	})
	if err != nil {
		t.Fatalf("ValidateSimulationPairAndTimelines(standalone overlap): %v", err)
	}
	if standaloneOverlap.Valid || standaloneOverlap.DenialCode != "TIMELINE_OVERLAP_FORBIDDEN" {
		t.Fatalf("expected TIMELINE_OVERLAP_FORBIDDEN for PLAYER_STANDALONE inside exited Group timeline, got %+v", standaloneOverlap)
	}

	// 3. Concurrency Race Test: 8 goroutines attempt NPC_OWNERSHIP_CLAIM on npcID simultaneously -> strictly 1 wins!
	const racers = 8
	var (
		wonCount atomic.Int32
		wg       sync.WaitGroup
	)
	wg.Add(racers)
	for i := 0; i < racers; i++ {
		go func() {
			defer wg.Done()
			racerID, rErr := uuid.NewV7()
			if rErr != nil {
				t.Errorf("uuid.NewV7: %v", rErr)
				return
			}
			res, claimErr := svc.ClaimUnownedNpc(ctx, service.ClaimNPCCommand{
				Actor:            domain.Actor{UserID: racerID, Role: domain.RolePlayer},
				TargetGroupID:    soloGroupID,
				CharacterID:      npcID,
				ReferenceSimDate: domain.SimDateFromTimeUTC(atSim),
			})
			if claimErr == nil && res.ClaimStatus == "CLAIMED" {
				wonCount.Add(1)
			}
		}()
	}
	wg.Wait()
	if got := wonCount.Load(); got != 1 {
		t.Fatalf("concurrent NPC_OWNERSHIP_CLAIM race: %d winners, want strictly 1", got)
	}

	// 4. Parental OWNERSHIP_AGREEMENT resolution + pending transfer + JetStream GDPR Art. 17 erasure preserving descendant lineages!
	agrID := mustIntUUIDv7(t)
	if _, err = appPool.Exec(ctx, `
		INSERT INTO character_registry.ownership_agreements
			(id, character_id, mother_player_id, father_player_id, proposed_owner_user_id, status)
		VALUES ($1, $2, $3, $4, $3, 'PENDING')
	`, agrID, childID, user2, user1); err != nil {
		t.Fatalf("insert pending ownership agreement: %v", err)
	}
	if _, err = svc.ResolveOwnershipAgreement(ctx, service.ResolveAgreementCommand{
		Actor: p2Actor, AgreementID: agrID, Accept: true, ProposedOwnerUserID: &user2,
	}); err != nil {
		t.Fatalf("ResolveOwnershipAgreement(parent 1): %v", err)
	}
	agrRes, err := svc.ResolveOwnershipAgreement(ctx, service.ResolveAgreementCommand{
		Actor: p1Actor, AgreementID: agrID, Accept: true,
	})
	if err != nil || agrRes.Agreement.Status != domain.AgreementStatusAgreed || agrRes.Child.OwnerUserID == nil || *agrRes.Child.OwnerUserID != user2 {
		t.Fatalf("ResolveOwnershipAgreement(parent 2): res=%+v err=%v", agrRes, err)
	}

	// Insert pending transfer for user1 so GDPR erasure cancels it & scrubs note.
	pendingXferID := mustIntUUIDv7(t)
	noteEnc, err := keyRing.Seal(ctx, crypto.ColumnAAD("character_registry", "character_transfers", "note_enc", pendingXferID.String()), []byte("Gift for friend"))
	if err != nil {
		t.Fatalf("Seal note_enc: %v", err)
	}
	if _, err = appPool.Exec(ctx, `
		INSERT INTO character_registry.character_transfers (
			id, character_id, transfer_type, transfer_scope, group_id,
			from_user_id, to_user_id, initiator_user_id, status,
			from_user_accepted_at, expires_at, note_enc, is_reversible, service_version
		)
		VALUES ($1, $2, 'GIFT', 'OUTSIDE_GROUP', NULL, $3, $4, $3, 'PENDING', now(), $5, $6, false, '0.2.0')
	`, pendingXferID, maleID, user1, user2, time.Now().UTC().Add(7*24*time.Hour), noteEnc); err != nil {
		t.Fatalf("insert pending transfer: %v", err)
	}

	// Verify CollectUserDataExport before erasure includes user1's 2 characters & scrubs user2 ID from agreement export.
	expBefore, err := svc.CollectUserDataExport(ctx, service.CollectExportCommand{UserID: user1, Role: domain.RolePlayer})
	if err != nil || !expBefore.HasData {
		t.Fatalf("CollectUserDataExport(before): res=%+v err=%v", expBefore, err)
	}
	var parsedExp domain.UserDataExport
	if err = json.Unmarshal(expBefore.PayloadJSON, &parsedExp); err != nil || len(parsedExp.OwnedCharacters) != 2 || len(parsedExp.Transfers) != 1 {
		t.Fatalf("unexpected export structure: %+v err=%v", parsedExp, err)
	}

	// Connect JetStream, publish UserGdprErasureCompletedEvent onto USERS_GOVERNANCE, verify Art. 19 ACK + descendant lineage preservation!
	nc, js, err := outbox.ConnectNATS(sharedcfg.EnvironmentLocal, sharedcfg.NATSConfig{
		URL: natsURL, ConnectTimeout: 5 * time.Second, ReconnectWait: time.Second, DrainTimeout: 5 * time.Second, MaxReconnects: 3, TLSMinVersion: "1.3",
	}, regEncCfg, nil)
	if err != nil {
		t.Fatalf("ConnectNATS: %v", err)
	}
	defer nc.Close()

	if _, err = js.CreateOrUpdateStream(ctx, jetstream.StreamConfig{
		Name:     svccfg.DefaultGDPRStreamName,
		Subjects: []string{service.SubjectUserGDPRErasureCompleted},
		Storage:  jetstream.FileStorage,
		Replicas: 1,
	}); err != nil {
		t.Fatalf("CreateOrUpdateStream(USERS_GOVERNANCE): %v", err)
	}
	if _, err = outbox.EnsureSimulationLifecycleStream(ctx, js, svccfg.DefaultOutboxStreamName, 1); err != nil {
		t.Fatalf("EnsureSimulationLifecycleStream: %v", err)
	}

	ackRec := &integrationGdprAckRecorder{done: make(chan struct{})}
	consumer, err := service.NewGDPRErasureConsumer(
		js, repo, ackRec, nil,
		svccfg.GDPRConsumerConfig{
			StreamName:   svccfg.DefaultGDPRStreamName,
			ConsumerName: svccfg.DefaultGDPRConsumerName,
			PollTimeout:  time.Second,
			BatchSize:    16,
		},
		"0.2.0", slog.New(slog.DiscardHandler), nil,
	)
	if err != nil {
		t.Fatalf("NewGDPRErasureConsumer: %v", err)
	}
	if err = consumer.Start(ctx); err != nil {
		t.Fatalf("consumer.Start: %v", err)
	}
	defer func() {
		sCtx, sCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer sCancel()
		if sErr := consumer.Shutdown(sCtx); sErr != nil {
			t.Errorf("consumer.Shutdown: %v", sErr)
		}
	}()

	gdprReqID := mustIntUUIDv7(t)
	evID := mustIntUUIDv7(t)
	anyPayload, err := anypb.New(&useradminv1.UserGdprErasureCompletedEvent{
		RequestId: &commonv1.Uuid{Value: gdprReqID.String()},
		UserId:    &commonv1.Uuid{Value: user1.String()},
	})
	if err != nil {
		t.Fatalf("anypb.New: %v", err)
	}
	wireEnv, err := proto.Marshal(&commonv1.EventEnvelope{
		EventId:         &commonv1.Uuid{Value: evID.String()},
		Subject:         service.SubjectUserGDPRErasureCompleted,
		CorrelationId:   &commonv1.Uuid{Value: gdprReqID.String()},
		ProducerService: "user-admin",
		ServiceVersion:  "0.1.1",
		SchemaVersion:   "v1",
		Payload:         anyPayload,
	})
	if err != nil {
		t.Fatalf("proto.Marshal: %v", err)
	}
	if _, err = js.Publish(ctx, service.SubjectUserGDPRErasureCompleted, wireEnv); err != nil {
		t.Fatalf("js.Publish(erasure): %v", err)
	}

	select {
	case <-ackRec.done:
	case <-time.After(10 * time.Second):
		t.Fatal("timed out waiting for GDPR consumer Art. 19 RecordErasureAck")
	}

	// Verify user1 characters detached (owner_user_id = NULL) while descendant childID + parentage edges remain 100% preserved!
	var user1Owned, parentCount int
	if err = appPool.QueryRow(ctx, `SELECT COUNT(*) FROM character_registry.characters WHERE owner_user_id = $1`, user1).Scan(&user1Owned); err != nil || user1Owned != 0 {
		t.Fatalf("expected 0 remaining user1 characters after GDPR erasure, got %d (err=%v)", user1Owned, err)
	}
	if err = appPool.QueryRow(ctx, `SELECT COUNT(*) FROM character_registry.character_parents WHERE child_character_id = $1`, childID).Scan(&parentCount); err != nil || parentCount != 2 {
		t.Fatalf("expected descendant family tree character_parents count=2 preserved, got %d (err=%v)", parentCount, err)
	}
	var xferStatus, xferReason string
	var xferNote []byte
	const expectedCanceledStatus = "CANCELLED" //nolint:misspell // PostgreSQL character_transfers status CHECK uses double-L spelling.
	if qErr := appPool.QueryRow(ctx, `SELECT status, cancellation_reason, note_enc FROM character_registry.character_transfers WHERE id = $1`, pendingXferID).Scan(&xferStatus, &xferReason, &xferNote); qErr != nil || xferStatus != expectedCanceledStatus || xferReason != "USER_INACTIVE" || len(xferNote) != 0 {
		t.Fatalf("expected canceled transfer with scrubbed note, got status=%s reason=%s noteLen=%d err=%v", xferStatus, xferReason, len(xferNote), qErr)
	}
}

func mustIntUUIDv7(t *testing.T) uuid.UUID {
	t.Helper()
	id, err := uuid.NewV7()
	if err != nil {
		t.Fatalf("uuid.NewV7: %v", err)
	}
	return id
}
