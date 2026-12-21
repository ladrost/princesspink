// SPDX-License-Identifier: BSD-3-Clause

//go:build integration

package repository_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/nats-io/nats.go/jetstream"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"
	"google.golang.org/protobuf/proto"

	sharedcfg "github.com/ladrost/princesspink/libs/config"
	"github.com/ladrost/princesspink/libs/crypto"
	characterv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/character/v1"
	commonv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/common/v1"
	"github.com/ladrost/princesspink/libs/uuid"
	svccfg "github.com/ladrost/princesspink/services/character-registry/internal/config"
	"github.com/ladrost/princesspink/services/character-registry/internal/domain"
	"github.com/ladrost/princesspink/services/character-registry/internal/outbox"
	"github.com/ladrost/princesspink/services/character-registry/internal/repository"
	"github.com/ladrost/princesspink/services/character-registry/internal/service"
)

const (
	intPGDBName = "princesspink"
	intRegKEK   = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef" +
		"fedcba9876543210fedcba9876543210fedcba9876543210fedcba9876543210"
	intGametesKEK = "abcdef0123456789abcdef0123456789abcdef0123456789abcdef0123456789" +
		"0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
)

var expectedCharacterRegistryTables = []string{
	"character_attribute_history",
	"character_breast_profiles",
	"character_egg_reserves",
	"character_female_reproductive_profiles",
	"character_generation_records",
	"character_genomes",
	"character_health_profiles",
	"character_intercourse_profiles",
	"character_male_reproductive_profiles",
	"character_medical_drugs",
	"character_parents",
	"character_transfers",
	"characters",
	"ejaculation_records",
	"encryption_keys",
	"group_character_participations",
	"group_desire_checkpoints",
	"health_adjustments",
	"lifecycle_events",
	"medical_drug_catalog",
	"menstruation_cycles",
	"npc_ownership_claims",
	"outbox_events",
	"ownership_agreements",
	"partner_bonds",
	"pregnancies",
	"roleplay_events",
	"schema_migrations",
	"simulation_runs",
	"weight_adjustments",
}

func randHexSecret(t *testing.T, nBytes int) string {
	t.Helper()
	b := make([]byte, nBytes)
	if _, err := rand.Read(b); err != nil {
		t.Fatalf("rand.Read: %v", err)
	}
	return hex.EncodeToString(b)
}

func containerEndpoint(ctx context.Context, t *testing.T, ctr testcontainers.Container, containerPort string) (string, int) {
	t.Helper()
	testcontainers.CleanupContainer(t, ctr)

	host, err := ctr.Host(ctx)
	if err != nil {
		t.Fatalf("container host: %v", err)
	}
	mapped, err := ctr.MappedPort(ctx, containerPort)
	if err != nil {
		t.Fatalf("container port %s: %v", containerPort, err)
	}
	port, err := strconv.Atoi(mapped.Port())
	if err != nil {
		t.Fatalf("parse mapped port %q: %v", mapped.Port(), err)
	}
	return host, port
}

func startPostgres19(ctx context.Context, t *testing.T, superPass string) (string, int) {
	t.Helper()

	ctr, err := testcontainers.GenericContainer(ctx, testcontainers.GenericContainerRequest{
		ContainerRequest: testcontainers.ContainerRequest{
			Image:        "postgres:19-alpine",
			ExposedPorts: []string{"5432/tcp"},
			Env: map[string]string{
				"POSTGRES_DB":          intPGDBName,
				"POSTGRES_USER":        "postgres",
				"POSTGRES_PASSWORD":    superPass,
				"POSTGRES_INITDB_ARGS": "--data-checksums --encoding=UTF8 --locale=C.UTF-8",
			},
			Cmd: []string{
				"postgres",
				"-c", "io_method=worker",
				"-c", "io_min_workers=2",
				"-c", "io_max_workers=4",
			},
			WaitingFor: wait.ForLog("database system is ready to accept connections").
				WithOccurrence(2).
				WithStartupTimeout(90 * time.Second),
		},
		Started: true,
	})
	if err != nil {
		t.Fatalf("start postgres:19-alpine container: %v", err)
	}
	return containerEndpoint(ctx, t, ctr, "5432/tcp")
}

func startNATSJetStream(ctx context.Context, t *testing.T) string {
	t.Helper()

	ctr, err := testcontainers.Run(
		ctx,
		"nats:2-alpine",
		testcontainers.WithExposedPorts("4222/tcp"),
		testcontainers.WithCmd("-js", "-sd", "/tmp/jetstream"),
		testcontainers.WithWaitStrategy(wait.ForLog("Server is ready").WithStartupTimeout(60*time.Second)),
	)
	if err != nil {
		t.Fatalf("start nats:2-alpine container: %v", err)
	}
	host, port := containerEndpoint(ctx, t, ctr, "4222/tcp")
	return fmt.Sprintf("nats://%s:%d", host, port)
}

func poolForRole(ctx context.Context, t *testing.T, host string, port int, user, pass string) *pgxpool.Pool {
	t.Helper()
	pool, err := repository.NewPool(ctx, sharedcfg.PostgresConfig{
		Host:              host,
		Port:              port,
		Database:          intPGDBName,
		User:              user,
		Password:          sharedcfg.NewSecret(pass),
		SSLMode:           "disable",
		AuthMode:          "password",
		IOMethod:          "worker",
		IOMinWorkers:      2,
		IOMaxWorkers:      4,
		MinConns:          0,
		MaxConns:          6,
		MaxConnLifetime:   5 * time.Minute,
		MaxConnIdleTime:   time.Minute,
		HealthCheckPeriod: 30 * time.Second,
		ConnectTimeout:    10 * time.Second,
		TLSMinVersion:     "1.3",
	}, sharedcfg.EnvironmentLocal, sharedcfg.EncryptionConfig{
		AEADAlgorithm: sharedcfg.AEADAlgorithmAES256GCM,
		TLSRequirePQ:  true,
	})
	if err != nil {
		t.Fatalf("NewPool(%s): %v", user, err)
	}
	return pool
}

func provisionCharacterRegistryRoles(ctx context.Context, t *testing.T, superPool *pgxpool.Pool, migPass, appPass string) {
	t.Helper()
	sql := fmt.Sprintf(`
		CREATE ROLE character_registry_migrator LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOINHERIT PASSWORD '%s';
		CREATE ROLE character_registry_app      LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOINHERIT PASSWORD '%s';

		REVOKE ALL ON DATABASE %s FROM PUBLIC;
		GRANT CONNECT ON DATABASE %s TO character_registry_migrator, character_registry_app;

		CREATE SCHEMA IF NOT EXISTS character_registry AUTHORIZATION character_registry_migrator;
		REVOKE ALL ON SCHEMA character_registry FROM PUBLIC;
		GRANT USAGE, CREATE ON SCHEMA character_registry TO character_registry_migrator;
		GRANT USAGE ON SCHEMA character_registry TO character_registry_app;

		CREATE EXTENSION IF NOT EXISTS btree_gist SCHEMA character_registry;

		ALTER ROLE character_registry_migrator IN DATABASE %s SET search_path = character_registry;
		ALTER ROLE character_registry_app      IN DATABASE %s SET search_path = character_registry;

		ALTER DEFAULT PRIVILEGES FOR ROLE character_registry_migrator IN SCHEMA character_registry
			REVOKE ALL ON TABLES FROM PUBLIC;
		ALTER DEFAULT PRIVILEGES FOR ROLE character_registry_migrator IN SCHEMA character_registry
			GRANT SELECT, INSERT, UPDATE, DELETE ON TABLES TO character_registry_app;
		ALTER DEFAULT PRIVILEGES FOR ROLE character_registry_migrator IN SCHEMA character_registry
			GRANT USAGE, SELECT ON SEQUENCES TO character_registry_app;
		ALTER DEFAULT PRIVILEGES FOR ROLE character_registry_migrator IN SCHEMA character_registry
			GRANT EXECUTE ON FUNCTIONS TO character_registry_app;
	`, migPass, appPass, intPGDBName, intPGDBName, intPGDBName, intPGDBName)
	if _, err := superPool.Exec(ctx, sql); err != nil {
		t.Fatalf("provision character_registry roles: %v", err)
	}
}

func TestCharacterRegistryMigrationsConstraintsTemporalLedgerAndOutbox(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()

	superPass := randHexSecret(t, 16)
	migPass := randHexSecret(t, 16)
	appPass := randHexSecret(t, 16)

	pgHost, pgPort := startPostgres19(ctx, t, superPass)
	natsURL := startNATSJetStream(ctx, t)

	superPool := poolForRole(ctx, t, pgHost, pgPort, "postgres", superPass)
	defer superPool.Close()

	provisionCharacterRegistryRoles(ctx, t, superPool, migPass, appPass)

	migPool := poolForRole(ctx, t, pgHost, pgPort, "character_registry_migrator", migPass)
	defer migPool.Close()

	regEncCfg := sharedcfg.EncryptionConfig{
		KEK:           sharedcfg.NewSecret(intRegKEK),
		AEADAlgorithm: sharedcfg.AEADAlgorithmAES256GCM,
		TLSRequirePQ:  true,
	}
	gamEncCfg := sharedcfg.EncryptionConfig{
		KEK:           sharedcfg.NewSecret(intGametesKEK),
		AEADAlgorithm: sharedcfg.AEADAlgorithmAES256GCM,
		TLSRequirePQ:  true,
	}

	// 1. Run Migrate twice for strict idempotency + verify all 30 tables exist.
	rep1, err := repository.Migrate(ctx, migPool, regEncCfg, gamEncCfg, nil)
	if err != nil {
		t.Fatalf("first Migrate: %v", err)
	}
	if len(rep1.AppliedVersions) != 1 || rep1.ActiveSchemaKey.KeyVersion != 1 {
		t.Fatalf("unexpected first migration report: %+v", rep1)
	}
	rep2, err := repository.Migrate(ctx, migPool, regEncCfg, gamEncCfg, nil)
	if err != nil {
		t.Fatalf("second Migrate (idempotency): %v", err)
	}
	if len(rep2.AppliedVersions) != 0 {
		t.Fatalf("expected 0 applied migrations on second run, got %v", rep2.AppliedVersions)
	}

	rows, err := migPool.Query(ctx, `
		SELECT tablename
		FROM pg_tables
		WHERE schemaname = 'character_registry'
		ORDER BY tablename ASC
	`)
	if err != nil {
		t.Fatalf("query pg_tables: %v", err)
	}
	var gotTables []string
	for rows.Next() {
		var name string
		if scanErr := rows.Scan(&name); scanErr != nil {
			t.Fatalf("scan tablename: %v", scanErr)
		}
		gotTables = append(gotTables, name)
	}
	rows.Close()
	if !slices.Equal(gotTables, expectedCharacterRegistryTables) {
		t.Fatalf("tables mismatch:\ngot:  %v\nwant: %v", gotTables, expectedCharacterRegistryTables)
	}

	// 2. Connect as least-privilege runtime character_registry_app and load keys.
	appPool := poolForRole(ctx, t, pgHost, pgPort, "character_registry_app", appPass)
	defer appPool.Close()

	regKEK, err := repository.DeriveRegistryKEK(regEncCfg)
	if err != nil {
		t.Fatalf("DeriveRegistryKEK: %v", err)
	}

	gamKEK, err := repository.DeriveGametesKEK(gamEncCfg)
	if err != nil {
		t.Fatalf("DeriveGametesKEK: %v", err)
	}

	keyRing, err := repository.VerifyEncryptionReady(ctx, appPool, regKEK)
	if err != nil {
		t.Fatalf("VerifyEncryptionReady: %v", err)
	}
	defer keyRing.Zeroize()

	repo, err := repository.NewRegistryRepo(appPool, keyRing, gamKEK)
	if err != nil {
		t.Fatalf("NewRegistryRepo: %v", err)
	}

	// Verify seeded medical_drug_catalog is readable and write-protected for app role.
	var drugCount int
	if err := appPool.QueryRow(ctx, `SELECT COUNT(*) FROM character_registry.medical_drug_catalog`).Scan(&drugCount); err != nil || drugCount != 2 {
		t.Fatalf("expected 2 seeded medical drugs, got %d (err=%v)", drugCount, err)
	}
	if _, err := appPool.Exec(ctx, `DELETE FROM character_registry.medical_drug_catalog`); err == nil {
		t.Fatal("expected REVOKE DELETE to forbid deleting medical_drug_catalog as character_registry_app")
	}

	// 3. Verify ppenc1 AEAD columns, HPKE gamete DEK wrapping, and constraints across key tables.
	motherID, _ := uuid.NewV7()
	fatherID, _ := uuid.NewV7()
	group1, _ := uuid.NewV7()
	group2, _ := uuid.NewV7()
	user1, _ := uuid.NewV7()
	user2, _ := uuid.NewV7()
	simRunID, _ := uuid.NewV7()
	cohortID, _ := uuid.NewV7()
	child1ID, _ := uuid.NewV7()
	child2ID, _ := uuid.NewV7()
	overlapChildID, _ := uuid.NewV7()

	rawEggDEK, _ := crypto.GenerateDEK()
	defer crypto.ZeroBytes(rawEggDEK)

	sealedTime := time.Date(1980, 6, 15, 0, 0, 0, 0, time.UTC)
	conceivedAt := time.Date(1945, 2, 1, 0, 0, 0, 0, time.UTC)
	pregResolved := time.Date(1945, 11, 8, 0, 0, 0, 0, time.UTC)
	pregRecovery := time.Date(1945, 12, 20, 0, 0, 0, 0, time.UTC)

	if err := repo.CreateCharacter(ctx, repository.CreateCharacterParams{
		Identity: domain.CharacterIdentity{
			ID:                   motherID,
			OwnerUserID:          &user1,
			CreationSource:       domain.CreationSourceSystemSeed,
			Name:                 "Elena Founder",
			Gender:               domain.GenderFemale,
			BloodType:            domain.BloodTypeONeg,
			LifecycleState:       domain.LifecycleAlive,
			LifeSimulationStatus: domain.LifeSimulationStatusLiveSimulating,
			DateOfBirth:          &domain.SimDate{Year: 1920, Month: 10, Day: 1},
		},
		BreastProfile: &domain.BreastProfile{
			BreastGeneticBaseline:      0.55,
			BreastTissueElasticityGene: 1.02,
			FibroglandularDensityGene:  0.60,
			BreastCancerGeneticRisk:    2.25,
			BreastVolumeML:             420,
			BreastSizeBand:             domain.BreastSizeMedium,
			BreastAgeAppearanceStage:   domain.BreastStageYouthfulFirm,
			BreastFirmnessIndex:        78,
			BreastAcheSeverity:         domain.BreastAcheNone,
			MammaryCurveVersion:        "1.0.0",
			UpdatedAtSim:               time.Date(1938, 10, 1, 0, 0, 0, 0, time.UTC),
		},
		FemaleProfile: &domain.FemaleReproductiveProfile{
			DateOfFirstMenstruation: &domain.SimDate{Year: 1933, Month: 5, Day: 1},
			DateOfFirstOvulation:    &domain.SimDate{Year: 1934, Month: 2, Day: 1},
			ClimacteriumState:       domain.ClimacteriumReproductive,
			LubricationQuality:      85,
			UpdatedAtSim:            time.Date(1938, 10, 1, 0, 0, 0, 0, time.UTC),
		},
		Intercourse: &domain.IntercourseProfile{
			FertilityScore:           82,
			LibidoScore:              75,
			IntercourseStamina:       80,
			DesirePointsMax:          30,
			DesirePointsCurrent:      24,
			DesireGeneticTemperament: 1.05,
			LastDesireUpdatedAtSim:   time.Date(1938, 10, 1, 0, 0, 0, 0, time.UTC),
			DesireCurveVersion:       "1.0.0",
			UpdatedAtSim:             time.Date(1938, 10, 1, 0, 0, 0, 0, time.UTC),
		},
		EggReserveURI:    fmt.Sprintf("egg_reserve_%s.sqlite.enc", motherID),
		EggReserveRawDEK: rawEggDEK,
		InitialEggCount:  400,
	}); err != nil {
		t.Fatalf("CreateCharacter(mother): %v", err)
	}

	// Verify ciphertext on disk in PostgreSQL carries ppenc1 binary header ("PP\x01") and is not plaintext.
	var storedNameEnc, wrappedEggDEK []byte
	if err := appPool.QueryRow(ctx, `SELECT name_enc FROM character_registry.characters WHERE id = $1`, motherID).Scan(&storedNameEnc); err != nil {
		t.Fatalf("read raw name_enc: %v", err)
	}
	if !bytes.HasPrefix(storedNameEnc, []byte{'P', 'P', 0x01}) || bytes.Contains(storedNameEnc, []byte("Elena Founder")) {
		t.Fatalf("expected ppenc1 AEAD ciphertext on characters.name_enc, got %q", storedNameEnc)
	}
	if err := appPool.QueryRow(ctx, `SELECT artifact_dek_wrapped FROM character_registry.character_egg_reserves WHERE character_id = $1`, motherID).Scan(&wrappedEggDEK); err != nil {
		t.Fatalf("read artifact_dek_wrapped: %v", err)
	}
	unwrappedEggDEK, err := repository.UnwrapGameteArtifactDEK(gamKEK, "egg_reserve", motherID, wrappedEggDEK)
	if err != nil || !bytes.Equal(unwrappedEggDEK, rawEggDEK) {
		t.Fatalf("gamete artifact DEK unwrap mismatch: err=%v", err)
	}
	crypto.ZeroBytes(unwrappedEggDEK)

	if err := repo.CreateCharacter(ctx, repository.CreateCharacterParams{
		Identity: domain.CharacterIdentity{
			ID:                   fatherID,
			OwnerUserID:          &user2,
			CreationSource:       domain.CreationSourceSystemSeed,
			Name:                 "Arthur Founder",
			Gender:               domain.GenderMale,
			BloodType:            domain.BloodTypeAPos,
			LifecycleState:       domain.LifecycleAlive,
			LifeSimulationStatus: domain.LifeSimulationStatusLiveSimulating,
			DateOfBirth:          &domain.SimDate{Year: 1919, Month: 1, Day: 1},
		},
		MaleProfile: &domain.MaleReproductiveProfile{
			DateOfFirstFertility:      &domain.SimDate{Year: 1933, Month: 1, Day: 1},
			ErectionQuality:           88,
			EjaculationQuality:        90,
			RefractoryPeriodMinutes:   30,
			PreferredBreastSizeBand:   domain.BreastSizeMedium,
			BreastPreferenceTolerance: 1.5,
			BreastVisualSalience:      0.7,
			UpdatedAtSim:              time.Date(1938, 10, 1, 0, 0, 0, 0, time.UTC),
		},
	}); err != nil {
		t.Fatalf("CreateCharacter(father): %v", err)
	}

	// Verify single active LIVE_PRIMARY constraint on group_character_participations.
	if _, err := appPool.Exec(ctx, `
		INSERT INTO character_registry.group_character_participations
			(group_id, character_id, participation_role, simulation_mode, entry_sim_date, status)
		VALUES ($1, $2, 'PLAYER_CHARACTER', 'LIVE_PRIMARY', $3, 'ACTIVE')
	`, group1, motherID, time.Date(1938, 1, 1, 0, 0, 0, 0, time.UTC)); err != nil {
		t.Fatalf("insert primary participation: %v", err)
	}
	if _, err := appPool.Exec(ctx, `
		INSERT INTO character_registry.group_character_participations
			(group_id, character_id, participation_role, simulation_mode, entry_sim_date, status)
		VALUES ($1, $2, 'PLAYER_CHARACTER', 'LIVE_PRIMARY', $3, 'ACTIVE')
	`, group2, motherID, time.Date(1945, 1, 1, 0, 0, 0, 0, time.UTC)); err == nil {
		t.Fatal("expected partial unique index to reject second active LIVE_PRIMARY participation")
	}

	// Verify REPLAY_IMMUTABLE group_character_participations row coexists cleanly.
	if _, err := appPool.Exec(ctx, `
		INSERT INTO character_registry.group_character_participations
			(group_id, character_id, participation_role, simulation_mode, entry_sim_date, status)
		VALUES ($1, $2, 'PLAYER_CHARACTER', 'REPLAY_IMMUTABLE', $3, 'ACTIVE')
	`, group2, motherID, time.Date(1945, 1, 1, 0, 0, 0, 0, time.UTC)); err != nil {
		t.Fatalf("insert REPLAY_IMMUTABLE participation: %v", err)
	}

	// Append baseline history BEFORE sealing COMPLETED, then seal mother as COMPLETED.
	if _, err := repo.AppendAttributeHistory(ctx, repository.AppendHistoryParams{
		CharacterID:     motherID,
		SourceGroupID:   &group1,
		EffectiveAtSim:  time.Date(1945, 7, 1, 0, 0, 0, 0, time.UTC),
		AttributeDomain: domain.AttributeDomainAnthropometric,
		AttributeKey:    "weight_kg",
		NewValueJSON:    []byte("59.0"),
		ChangeSource:    domain.HistorySourceSimTick,
		ServiceVersion:  "0.1.0",
	}); err != nil {
		t.Fatalf("append baseline history: %v", err)
	}

	if _, err := appPool.Exec(ctx, `
		UPDATE character_registry.characters
		SET life_simulation_status = 'COMPLETED',
		    lifecycle_state = 'DECEASED',
		    date_of_death = DATE '1980-06-15',
		    natural_cause_category = 'SENESCENCE_NATURAL',
		    simulated_until_sim = $2
		WHERE id = $1
	`, motherID, sealedTime); err != nil {
		t.Fatalf("seal COMPLETED character: %v", err)
	}

	// Verify REVOKE UPDATE, DELETE on character_attribute_history for character_registry_app.
	var pgErr *pgconn.PgError
	if _, delErr := appPool.Exec(ctx, `DELETE FROM character_registry.character_attribute_history WHERE character_id = $1`, motherID); !errors.As(delErr, &pgErr) || pgErr.Code != "42501" {
		t.Fatalf("expected insufficient_privilege 42501 on DELETE character_attribute_history, got %v", delErr)
	}

	// Verify 2-scalar-UUID CHECK on simulation_runs rejects identical IDs, accepts valid 1M + 1F pair.
	if _, err := appPool.Exec(ctx, `
		INSERT INTO character_registry.simulation_runs
			(id, scope, group_id, initiated_by_user_id, actor_role, male_character_id, female_character_id, simulated_at_sim, outcome, prng_seed_enc, service_version)
		VALUES ($1, 'GROUP', $2, $3, 'GAME_MASTER', $4, $4, $5, 'CONCEIVED', $6, '0.1.0')
	`, simRunID, group2, user1, motherID, conceivedAt, []byte("seed")); err == nil {
		t.Fatal("expected CHECK (male_character_id <> female_character_id) rejection")
	}
	if _, err := appPool.Exec(ctx, `
		INSERT INTO character_registry.simulation_runs
			(id, scope, group_id, initiated_by_user_id, actor_role, male_character_id, female_character_id, simulated_at_sim, outcome, prng_seed_enc, service_version)
		VALUES ($1, 'GROUP', $2, $3, 'GAME_MASTER', $4, $5, $6, 'CONCEIVED', $7, '0.1.0')
	`, simRunID, group2, user1, fatherID, motherID, conceivedAt, []byte("seed")); err != nil {
		t.Fatalf("insert valid simulation_run: %v", err)
	}

	// Verify btree_gist twin exclusion on character_registry.pregnancies!
	for _, cid := range []uuid.UUID{child1ID, child2ID, overlapChildID} {
		if cErr := repo.CreateCharacter(ctx, repository.CreateCharacterParams{
			Identity: domain.CharacterIdentity{
				ID:                   cid,
				OriginGroupID:        &group2,
				CreationSource:       domain.CreationSourceConception,
				Name:                 "Child",
				Gender:               domain.GenderFemale,
				BloodType:            domain.BloodTypeAPos,
				LifecycleState:       domain.LifecycleAlive,
				LifeSimulationStatus: domain.LifeSimulationStatusLiveSimulating,
				ConceivedAtSim:       &conceivedAt,
				DateOfBirth:          &domain.SimDate{Year: 1945, Month: 11, Day: 8},
				MotherID:             &motherID,
				FatherID:             &fatherID,
			},
		}); cErr != nil {
			t.Fatalf("CreateCharacter(child %s): %v", cid, cErr)
		}
	}

	// Verify character_parents cycle prevention rejects inserting child1 as mother's parent? (Gender/chronological + cycle check!)
	if _, cycErr := appPool.Exec(ctx, `
		INSERT INTO character_registry.character_parents (child_character_id, parent_role, parent_character_id)
		VALUES ($1, 'MOTHER', $2)
	`, motherID, child1ID); cycErr == nil {
		t.Fatal("expected character_parents trigger to reject cycle/non-conception/chronological violation")
	}

	// Twin 1 + Twin 2 share gestation_cohort_id -> MUST succeed under btree_gist exclusion!
	preg1ID, _ := uuid.NewV7()
	preg2ID, _ := uuid.NewV7()
	for _, pair := range []struct {
		pid   uuid.UUID
		child uuid.UUID
	}{{preg1ID, child1ID}, {preg2ID, child2ID}} {
		if _, pErr := appPool.Exec(ctx, `
			INSERT INTO character_registry.pregnancies (
				id, child_character_id, mother_id, group_id, simulation_run_id,
				gestation_cohort_id, outcome, is_clinically_recognized, risk_band,
				contributing_factors_enc, started_at_sim, resolved_at_sim, recovery_end_sim,
				is_reappearance_pregnancy, service_version
			)
			VALUES ($1, $2, $3, $4, $5, $6, 'LIVE_BIRTH', true, 'LOW', $7, $8, $9, $10, true, '0.1.0')
		`, pair.pid, pair.child, motherID, group2, simRunID, cohortID, []byte("enc"), conceivedAt, pregResolved, pregRecovery); pErr != nil {
			t.Fatalf("insert twin pregnancy %s: %v", pair.pid, pErr)
		}
	}

	// Distinct non-twin overlapping pregnancy on same mother -> MUST fail with exclusion violation!
	overlapPregID, _ := uuid.NewV7()
	if _, ovErr := appPool.Exec(ctx, `
		INSERT INTO character_registry.pregnancies (
			id, child_character_id, mother_id, group_id, simulation_run_id,
			gestation_cohort_id, outcome, is_clinically_recognized, risk_band,
			contributing_factors_enc, started_at_sim, resolved_at_sim, recovery_end_sim,
			is_reappearance_pregnancy, service_version
		)
		VALUES ($1, $2, $3, $4, $5, NULL, 'LIVE_BIRTH', true, 'LOW', $6, $7, $8, $9, true, '0.1.0')
	`, overlapPregID, overlapChildID, motherID, group2, simRunID, []byte("enc"), time.Date(1945, 6, 1, 0, 0, 0, 0, time.UTC), pregResolved, pregRecovery); ovErr == nil {
		t.Fatal("expected btree_gist exclusion constraint to reject overlapping non-twin pregnancy")
	}

	// Verify character_transfers irreversibility trigger + CHECKs.
	xferID, _ := uuid.NewV7()
	nowUTC := time.Now().UTC()
	if _, xErr := appPool.Exec(ctx, `
		INSERT INTO character_registry.character_transfers (
			id, character_id, transfer_type, transfer_scope, group_id,
			from_user_id, to_user_id, initiator_user_id, status,
			from_user_accepted_at, to_user_accepted_at, expires_at, completed_at,
			is_reversible, service_version, created_at
		)
		VALUES ($1, $2, 'GIFT', 'IN_GROUP', $3, $4, $5, $4, 'COMPLETED', $6, $6, $7, $6, true, '0.1.0', $6)
	`, xferID, child1ID, group2, user1, user2, nowUTC, nowUTC.Add(7*24*time.Hour)); xErr != nil {
		t.Fatalf("insert reversible IN_GROUP transfer: %v", xErr)
	}
	if _, sealErr := appPool.Exec(ctx, `
		UPDATE character_registry.character_transfers
		SET is_reversible = false, irreversible_at = now()
		WHERE id = $1
	`, xferID); sealErr != nil {
		t.Fatalf("seal IN_GROUP transfer irreversible: %v", sealErr)
	}
	if _, revertAfterSealErr := appPool.Exec(ctx, `
		UPDATE character_registry.character_transfers
		SET status = 'REVERTED', reverted_by_gm_id = $2, reverted_at = now(), reversion_reason_enc = $3
		WHERE id = $1
	`, xferID, user1, []byte("enc")); revertAfterSealErr == nil {
		t.Fatal("expected sealed irreversible transfer update to be blocked by trigger")
	}

	// 4. End-to-end RegistryService + GetCharacterStateAtSimTick + NATS Outbox Relay!
	nc, js, err := outbox.ConnectNATS(sharedcfg.EnvironmentLocal, sharedcfg.NATSConfig{
		URL:            natsURL,
		ConnectTimeout: 5 * time.Second,
		ReconnectWait:  time.Second,
		DrainTimeout:   5 * time.Second,
		MaxReconnects:  3,
		TLSMinVersion:  "1.3",
	}, regEncCfg, nil)
	if err != nil {
		t.Fatalf("ConnectNATS: %v", err)
	}
	defer nc.Close()

	if _, streamErr := outbox.EnsureSimulationLifecycleStream(ctx, js, svccfg.DefaultOutboxStreamName, 1); streamErr != nil {
		t.Fatalf("EnsureSimulationLifecycleStream: %v", streamErr)
	}

	outboxStore, err := repository.NewOutboxStore(appPool, keyRing)
	if err != nil {
		t.Fatalf("NewOutboxStore: %v", err)
	}
	pub, err := outbox.NewJetStreamPublisher(js, nil)
	if err != nil {
		t.Fatalf("NewJetStreamPublisher: %v", err)
	}
	relay, err := outbox.NewRelay(outboxStore, pub, svccfg.OutboxConfig{
		StreamName:     svccfg.DefaultOutboxStreamName,
		PollInterval:   100 * time.Millisecond,
		PublishTimeout: 5 * time.Second,
		BatchSize:      10,
	}, nil, nil)
	if err != nil {
		t.Fatalf("NewRelay: %v", err)
	}

	svc, err := service.NewRegistryService(repo, nil, nil, "0.1.0")
	if err != nil {
		t.Fatalf("NewRegistryService: %v", err)
	}

	// Non-pregnancy append on COMPLETED mother fails with ErrReplayImmutable.
	if _, nonPregErr := svc.AppendAttributeHistory(ctx, service.AppendHistoryCommand{
		CharacterID:     motherID,
		SourceGroupID:   &group2,
		EffectiveAtSim:  time.Date(1945, 5, 1, 0, 0, 0, 0, time.UTC),
		AttributeDomain: domain.AttributeDomainAnthropometric,
		AttributeKey:    "weight_kg",
		NewValueJSON:    []byte("67.0"),
		ChangeSource:    domain.HistorySourceGMAdjustment,
	}); !errors.Is(nonPregErr, domain.ErrReplayImmutable) {
		t.Fatalf("expected ErrReplayImmutable on non-pregnancy append to COMPLETED character, got %v", nonPregErr)
	}

	// Valid §2.8.3 reappearance pregnancy maternal writes append cleanly and emit outbox events!
	for _, item := range []struct {
		dom domain.AttributeDomain
		key string
		val string
		ts  time.Time
	}{
		{domain.AttributeDomainAnthropometric, "weight_kg", `69.5`, time.Date(1945, 8, 1, 0, 0, 0, 0, time.UTC)},
		{domain.AttributeDomainAppearance, "breast_volume_ml", `610.0`, time.Date(1945, 8, 1, 0, 0, 0, 0, time.UTC)},
		{domain.AttributeDomainReproduction, "rh_sensitized", `true`, pregResolved},
	} {
		if _, appErr := svc.AppendAttributeHistory(ctx, service.AppendHistoryCommand{
			CharacterID:                  motherID,
			SourceGroupID:                &group2,
			PregnancyID:                  &preg1ID,
			EffectiveAtSim:               item.ts,
			AttributeDomain:              item.dom,
			AttributeKey:                 item.key,
			NewValueJSON:                 []byte(item.val),
			ChangeSource:                 domain.HistorySourceReappearanceGestation,
			IsReappearancePregnancyWrite: true,
		}); appErr != nil {
			t.Fatalf("AppendAttributeHistory(%s): %v", item.key, appErr)
		}
	}

	// In-window snapshot resolves pregnancy overrides (69.5 kg, active preg1ID) and hides 1980 death!
	inWinSnap, err := svc.GetCharacterStateAtSimTick(ctx, service.GetCharacterStateParams{
		CharacterID:   motherID,
		AtSim:         time.Date(1945, 9, 1, 0, 0, 0, 0, time.UTC),
		GroupID:       &group2,
		DiscoveryMode: domain.DiscoveryModeRealisticFog,
	})
	if err != nil {
		t.Fatalf("GetCharacterStateAtSimTick(in-window): %v", err)
	}
	if inWinSnap.WeightKG == nil || *inWinSnap.WeightKG != 69.5 || inWinSnap.Identity.DateOfDeath != nil {
		t.Fatalf("unexpected in-window snapshot: weight=%v dod=%v", inWinSnap.WeightKG, inWinSnap.Identity.DateOfDeath)
	}

	// Post-recovery snapshot converges back to baseline 59.0 kg while preserving monotonic rh_sensitized=true!
	postSnap, err := svc.GetCharacterStateAtSimTick(ctx, service.GetCharacterStateParams{
		CharacterID:   motherID,
		AtSim:         time.Date(1946, 2, 1, 0, 0, 0, 0, time.UTC),
		GroupID:       &group2,
		DiscoveryMode: domain.DiscoveryModeClinicalTransparent,
	})
	if err != nil {
		t.Fatalf("GetCharacterStateAtSimTick(post-recovery): %v", err)
	}
	if postSnap.WeightKG == nil || *postSnap.WeightKG != 59.0 || !postSnap.FemaleReproduction.RhSensitized {
		t.Fatalf("unexpected post-recovery convergence: weight=%v rh=%v", postSnap.WeightKG, postSnap.FemaleReproduction.RhSensitized)
	}

	// Relay encrypted outbox events to SIMULATION_LIFECYCLE and read back via JetStream consumer!
	flushed, err := relay.FlushOnce(ctx)
	if err != nil || flushed != 3 {
		t.Fatalf("relay.FlushOnce: count=%d err=%v (want 3)", flushed, err)
	}

	stream, err := js.Stream(ctx, svccfg.DefaultOutboxStreamName)
	if err != nil {
		t.Fatalf("js.Stream: %v", err)
	}
	cons, err := stream.OrderedConsumer(ctx, jetstream.OrderedConsumerConfig{
		FilterSubjects: []string{"character.history.appended"},
	})
	if err != nil {
		t.Fatalf("OrderedConsumer: %v", err)
	}
	msgBatch, err := cons.Fetch(3, jetstream.FetchMaxWait(5*time.Second))
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	var received int
	for msg := range msgBatch.Messages() {
		var env commonv1.EventEnvelope
		if unmErr := proto.Unmarshal(msg.Data(), &env); unmErr != nil {
			t.Fatalf("unmarshal JetStream EventEnvelope: %v", unmErr)
		}
		var evt characterv1.CharacterHistoryAppendedEvent
		if unmErr := env.GetPayload().UnmarshalTo(&evt); unmErr != nil {
			t.Fatalf("unmarshal Any: %v", unmErr)
		}
		if evt.GetCharacterId().GetValue() != motherID.String() {
			t.Fatalf("unexpected character_id in JetStream payload: %q", evt.GetCharacterId().GetValue())
		}
		received++
	}
	if received != 3 {
		t.Fatalf("received %d JetStream messages, want 3", received)
	}
}
