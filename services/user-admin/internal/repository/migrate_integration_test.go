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
	"math"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"
	"google.golang.org/protobuf/types/known/timestamppb"

	sharedcfg "github.com/ladrost/princesspink/libs/config"
	"github.com/ladrost/princesspink/libs/crypto"
	"github.com/ladrost/princesspink/libs/logging"
	commonv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/common/v1"
	useradminv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/useradmin/v1"
	"github.com/ladrost/princesspink/libs/uuid"
	svccfg "github.com/ladrost/princesspink/services/user-admin/internal/config"
	"github.com/ladrost/princesspink/services/user-admin/internal/domain"
	"github.com/ladrost/princesspink/services/user-admin/internal/outbox"
	"github.com/ladrost/princesspink/services/user-admin/internal/repository"
)

const (
	integrationPGDBName      = "princesspink"
	integrationHexKEK        = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef" + "fedcba9876543210fedcba9876543210fedcba9876543210fedcba9876543210"
	integrationWrongHexKEK   = "abcdef0123456789abcdef0123456789abcdef0123456789abcdef0123456789" + "0123456789fedcba0123456789fedcba0123456789fedcba0123456789fedcba"
	integrationHexBidxMaster = "a1b2c3d4e5f60718293a4b5c6d7e8f90" + "112233445566778899aabbccddeeff00" + "102030405060708090a0b0c0d0e0f001"
)

var expectedUserAdminTables = []string{
	"audit_logs",
	"eco_mode_policies",
	"email_change_tokens",
	"email_verification_tokens",
	"encryption_keys",
	"gdpr_export_artifacts",
	"gdpr_recipient_acknowledgments",
	"gdpr_requests",
	"gm_promotion_requests",
	"group_invitations",
	"group_memberships",
	"groups",
	"mfa_credentials",
	"mfa_recovery_codes",
	"outbox_events",
	"password_reset_tokens",
	"schema_migrations",
	"sessions",
	"system_state",
	"user_bans",
	"user_consents",
	"user_erasure_keys",
	"users",
}

func randomHexToken(t *testing.T, numBytes int) string {
	t.Helper()
	buf := make([]byte, numBytes)
	if _, err := rand.Read(buf); err != nil {
		t.Fatalf("crypto/rand.Read(): %v", err)
	}
	return hex.EncodeToString(buf)
}

func startPostgres19(ctx context.Context, t *testing.T, superSecret string) (host string, port int, cleanup func()) {
	t.Helper()

	ctr, err := testcontainers.Run(
		ctx,
		"postgres:19-alpine",
		testcontainers.WithExposedPorts("5432/tcp"),
		testcontainers.WithEnv(map[string]string{
			"POSTGRES_DB":          integrationPGDBName,
			"POSTGRES_USER":        "postgres",
			"POSTGRES_PASSWORD":    superSecret,
			"POSTGRES_INITDB_ARGS": "--data-checksums --encoding=UTF8 --locale=C.UTF-8",
		}),
		testcontainers.WithCmd(
			"postgres",
			"-c", "io_method=worker",
			"-c", "io_min_workers=2",
			"-c", "io_max_workers=4",
		),
		testcontainers.WithWaitStrategy(
			wait.ForLog("database system is ready to accept connections").
				WithOccurrence(2).
				WithStartupTimeout(90*time.Second),
		),
	)
	if err != nil {
		t.Fatalf("start postgres:19-alpine container: %v", err)
	}

	h, err := ctr.Host(ctx)
	if err != nil {
		terminateContainer(t, ctr)
		t.Fatalf("postgres host: %v", err)
	}
	mappedPort, err := ctr.MappedPort(ctx, "5432/tcp")
	if err != nil {
		terminateContainer(t, ctr)
		t.Fatalf("postgres mapped port: %v", err)
	}
	p, err := strconv.Atoi(mappedPort.Port())
	if err != nil {
		terminateContainer(t, ctr)
		t.Fatalf("parse postgres port: %v", err)
	}

	return h, p, func() {
		terminateContainer(t, ctr)
	}
}

func terminateContainer(t *testing.T, ctr testcontainers.Container) {
	t.Helper()
	if termErr := testcontainers.TerminateContainer(ctr); termErr != nil {
		t.Logf("terminate container: %v", termErr)
	}
}

func startNATSJetStream(ctx context.Context, t *testing.T) (natsURL string, cleanup func()) {
	t.Helper()

	ctr, err := testcontainers.Run(
		ctx,
		"nats:2-alpine",
		testcontainers.WithExposedPorts("4222/tcp"),
		testcontainers.WithCmd("-js", "-sd", "/tmp/jetstream"),
		testcontainers.WithWaitStrategy(
			wait.ForLog("Server is ready").WithStartupTimeout(60*time.Second),
		),
	)
	if err != nil {
		t.Fatalf("start nats:2-alpine container: %v", err)
	}

	h, err := ctr.Host(ctx)
	if err != nil {
		terminateContainer(t, ctr)
		t.Fatalf("nats host: %v", err)
	}
	mappedPort, err := ctr.MappedPort(ctx, "4222/tcp")
	if err != nil {
		terminateContainer(t, ctr)
		t.Fatalf("nats mapped port: %v", err)
	}

	return fmt.Sprintf("nats://%s:%s", h, mappedPort.Port()), func() {
		terminateContainer(t, ctr)
	}
}

func connectPoolForRole(ctx context.Context, t *testing.T, host string, port int, user, pass string) *pgxpool.Pool {
	t.Helper()
	pgCfg := sharedcfg.PostgresConfig{
		Host:              host,
		Port:              port,
		Database:          integrationPGDBName,
		User:              user,
		Password:          sharedcfg.NewSecret(pass),
		SSLMode:           "disable",
		AuthMode:          "password",
		IOMethod:          "worker",
		IOMinWorkers:      2,
		IOMaxWorkers:      4,
		MinConns:          0,
		MaxConns:          4,
		MaxConnLifetime:   5 * time.Minute,
		MaxConnIdleTime:   time.Minute,
		HealthCheckPeriod: 30 * time.Second,
		ConnectTimeout:    10 * time.Second,
		TLSMinVersion:     "1.3",
	}
	pool, err := repository.NewPool(ctx, pgCfg, sharedcfg.EnvironmentLocal, sharedcfg.EncryptionConfig{
		AEADAlgorithm: sharedcfg.AEADAlgorithmAES256GCM,
		TLSRequirePQ:  true,
	})
	if err != nil {
		t.Fatalf("NewPool(%s): %v", user, err)
	}
	return pool
}

func provisionLeastPrivilegeRoles(ctx context.Context, t *testing.T, superPool *pgxpool.Pool, migratorSecret, appSecret string) {
	t.Helper()

	initSQL := fmt.Sprintf(`
		CREATE ROLE user_admin_migrator LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOINHERIT PASSWORD '%s';
		CREATE ROLE user_admin_app      LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOINHERIT PASSWORD '%s';

		REVOKE ALL ON DATABASE %s FROM PUBLIC;
		GRANT CONNECT ON DATABASE %s TO user_admin_migrator, user_admin_app;

		CREATE SCHEMA IF NOT EXISTS user_admin AUTHORIZATION user_admin_migrator;
		REVOKE ALL ON SCHEMA user_admin FROM PUBLIC;
		GRANT USAGE, CREATE ON SCHEMA user_admin TO user_admin_migrator;
		GRANT USAGE ON SCHEMA user_admin TO user_admin_app;

		ALTER ROLE user_admin_migrator IN DATABASE %s SET search_path = user_admin;
		ALTER ROLE user_admin_app      IN DATABASE %s SET search_path = user_admin;

		ALTER DEFAULT PRIVILEGES FOR ROLE user_admin_migrator IN SCHEMA user_admin
			REVOKE ALL ON TABLES FROM PUBLIC;
		ALTER DEFAULT PRIVILEGES FOR ROLE user_admin_migrator IN SCHEMA user_admin
			GRANT SELECT, INSERT, UPDATE, DELETE ON TABLES TO user_admin_app;
		ALTER DEFAULT PRIVILEGES FOR ROLE user_admin_migrator IN SCHEMA user_admin
			GRANT USAGE, SELECT ON SEQUENCES TO user_admin_app;
		ALTER DEFAULT PRIVILEGES FOR ROLE user_admin_migrator IN SCHEMA user_admin
			GRANT EXECUTE ON FUNCTIONS TO user_admin_app;
	`, migratorSecret, appSecret, integrationPGDBName, integrationPGDBName, integrationPGDBName, integrationPGDBName)

	if _, err := superPool.Exec(ctx, initSQL); err != nil {
		t.Fatalf("provision least-privilege roles: %v", err)
	}
}

func TestUserAdminFoundationIntegration(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()

	superSecret := randomHexToken(t, 16)
	migratorSecret := randomHexToken(t, 16)
	appSecret := randomHexToken(t, 16)

	pgHost, pgPort, stopPG := startPostgres19(ctx, t, superSecret)
	defer stopPG()

	natsURL, stopNATS := startNATSJetStream(ctx, t)
	defer stopNATS()

	superPool := connectPoolForRole(ctx, t, pgHost, pgPort, "postgres", superSecret)
	defer superPool.Close()
	provisionLeastPrivilegeRoles(ctx, t, superPool, migratorSecret, appSecret)

	migratorPool := connectPoolForRole(ctx, t, pgHost, pgPort, "user_admin_migrator", migratorSecret)
	defer migratorPool.Close()

	encCfg := sharedcfg.EncryptionConfig{
		KEK:           sharedcfg.NewSecret(integrationHexKEK),
		AEADAlgorithm: sharedcfg.AEADAlgorithmAES256GCM,
		TLSRequirePQ:  true,
	}

	// 1. Double-run `Migrate` idempotency across all 23 tables & KEK verification.
	report1, err := repository.Migrate(ctx, migratorPool, encCfg, nil)
	if err != nil {
		t.Fatalf("first Migrate() failed: %v", err)
	}
	if report1.Baseline.ServerVersionNum < repository.MinPostgresVersionNum {
		t.Fatalf("ServerVersionNum = %d, want >= %d", report1.Baseline.ServerVersionNum, repository.MinPostgresVersionNum)
	}
	if report1.Baseline.DataChecksums != "on" || report1.Baseline.IOMethod == "io_uring" {
		t.Fatalf("unexpected PostgreSQL 19 baseline: %+v", report1.Baseline)
	}
	if len(report1.AppliedVersions) != 1 || report1.AppliedVersions[0] != 1 {
		t.Fatalf("first AppliedVersions = %v, want [1]", report1.AppliedVersions)
	}
	if report1.ActiveSchemaKey.KeyVersion != 1 || report1.ActiveSchemaKey.Status != crypto.KeyStatusActive {
		t.Fatalf("unexpected ActiveSchemaKey: %+v", report1.ActiveSchemaKey)
	}

	// Second run must be completely idempotent (zero re-applied migrations, same DEKID).
	report2, err := repository.Migrate(ctx, migratorPool, encCfg, nil)
	if err != nil {
		t.Fatalf("second Migrate() failed: %v", err)
	}
	if len(report2.AppliedVersions) != 0 {
		t.Fatalf("second AppliedVersions = %v, want empty", report2.AppliedVersions)
	}
	if report2.ActiveSchemaKey.DEKID != report1.ActiveSchemaKey.DEKID {
		t.Fatalf("second Migrate() DEKID changed: got %s, want %s", report2.ActiveSchemaKey.DEKID, report1.ActiveSchemaKey.DEKID)
	}

	// Wrong KEK must fail fast during Migrate verification.
	wrongEncCfg := encCfg
	wrongEncCfg.KEK = sharedcfg.NewSecret(integrationWrongHexKEK)
	if _, wrongKEKErr := repository.Migrate(ctx, migratorPool, wrongEncCfg, nil); wrongKEKErr == nil {
		t.Fatal("Migrate() with wrong USER_ADMIN_KEK_FILE unexpectedly succeeded")
	}

	verify23TablesAndComments(ctx, t, migratorPool)

	// 2. Runtime `user_admin_app` pool, KeyRing, Triggers, REVOKE & Zero-Plaintext.
	appPool := connectPoolForRole(ctx, t, pgHost, pgPort, "user_admin_app", appSecret)
	defer appPool.Close()

	kek, err := repository.DeriveKEK(encCfg)
	if err != nil {
		t.Fatalf("DeriveKEK() error: %v", err)
	}
	keyRing, err := repository.LoadKeyRing(ctx, appPool, kek)
	if err != nil {
		t.Fatalf("LoadKeyRing() error: %v", err)
	}
	defer keyRing.Zeroize()

	bidxRing, err := crypto.NewBlindIndexRing(crypto.BlindIndexKeyEntry{
		Version: 1,
		Status:  crypto.KeyStatusActive,
		Key:     mustDecodeHex(t, integrationHexBidxMaster),
	})
	if err != nil {
		t.Fatalf("NewBlindIndexRing() error: %v", err)
	}
	defer bidxRing.Zeroize()

	adminID, playerID, scientistID, gmID := seedAndVerifyUsersTriggersAndSeals(ctx, t, appPool, kek, keyRing, bidxRing)
	verifyGroupMembershipAndWorkflowConstraints(ctx, t, appPool, keyRing, adminID, playerID, scientistID, gmID)
	verifyAppRoleRevokeProtection(ctx, t, appPool, keyRing, adminID, playerID)

	// 3. PostgreSQL 19 `RETURNING OLD, NEW` Zero-PII Encrypted Audit Helper.
	verifyReturningOldNewZeroPIIAudit(ctx, t, appPool, keyRing, adminID, playerID)

	// 4. Atomic Transactional Outbox Relay to Real NATS JetStream (`USERS_GOVERNANCE`).
	verifyTransactionalOutboxRelay(ctx, t, appPool, keyRing, natsURL, playerID)
}

func verify23TablesAndComments(ctx context.Context, t *testing.T, db repository.DBTX) {
	t.Helper()

	rows, err := db.Query(ctx, `
		SELECT table_name
		FROM information_schema.tables
		WHERE table_schema = 'user_admin' AND table_type = 'BASE TABLE'
		ORDER BY table_name ASC
	`)
	if err != nil {
		t.Fatalf("query information_schema.tables: %v", err)
	}
	defer rows.Close()

	var actual []string
	for rows.Next() {
		var name string
		if scanErr := rows.Scan(&name); scanErr != nil {
			t.Fatalf("scan table_name: %v", scanErr)
		}
		actual = append(actual, name)
	}
	if rowsErr := rows.Err(); rowsErr != nil {
		t.Fatalf("iterate tables: %v", rowsErr)
	}

	if !slices.Equal(actual, expectedUserAdminTables) {
		t.Fatalf("user_admin tables mismatch:\ngot  (%d): %v\nwant (%d): %v", len(actual), actual, len(expectedUserAdminTables), expectedUserAdminTables)
	}

	var commentedTables int
	if countErr := db.QueryRow(ctx, `
		SELECT count(*)
		FROM pg_class c
		JOIN pg_namespace n ON n.oid = c.relnamespace
		JOIN pg_description d ON d.objoid = c.oid AND d.objsubid = 0
		WHERE n.nspname = 'user_admin' AND c.relkind = 'r'
	`).Scan(&commentedTables); countErr != nil {
		t.Fatalf("count table comments: %v", countErr)
	}
	if commentedTables != len(expectedUserAdminTables) {
		t.Fatalf("commented tables = %d, want %d", commentedTables, len(expectedUserAdminTables))
	}

	var tierCommentedCols int
	if colErr := db.QueryRow(ctx, `
		SELECT count(*)
		FROM pg_class c
		JOIN pg_namespace n ON n.oid = c.relnamespace
		JOIN pg_attribute a ON a.attrelid = c.oid AND a.attnum > 0 AND NOT a.attisdropped
		JOIN pg_description d ON d.objoid = c.oid AND d.objsubid = a.attnum
		WHERE n.nspname = 'user_admin'
		  AND c.relkind = 'r'
		  AND d.description ~ '^TIER_[0-3]_'
	`).Scan(&tierCommentedCols); colErr != nil {
		t.Fatalf("count tier column comments: %v", colErr)
	}
	if tierCommentedCols < 150 {
		t.Fatalf("expected all user_admin columns to carry TIER_0..3 comments, got %d", tierCommentedCols)
	}
}

func insertEncryptedUser(
	ctx context.Context,
	t *testing.T,
	db repository.DBTX,
	kek *crypto.KEKPrivateKey,
	schemaRing *crypto.KeyRing,
	bidxRing *crypto.BlindIndexRing,
	email, displayName string,
	role domain.Role,
) uuid.UserID {
	t.Helper()

	userID, err := uuid.NewUserID()
	if err != nil {
		t.Fatalf("NewUserID(): %v", err)
	}

	userDEK, err := crypto.GenerateDEK()
	if err != nil {
		t.Fatalf("GenerateDEK(): %v", err)
	}
	defer crypto.ZeroBytes(userDEK)

	wrappedUserDEK, err := crypto.WrapDEK(kek.PublicKey(), userDEK, fmt.Appendf(nil, "princesspink:v1:user_admin.user_erasure_keys:%s", userID))
	if err != nil {
		t.Fatalf("WrapDEK(user): %v", err)
	}
	userRing, err := crypto.NewKeyRing(crypto.KeyEntry{
		Version:   1,
		Algorithm: crypto.AlgAES256GCM,
		Status:    crypto.KeyStatusActive,
		DEK:       userDEK,
	})
	if err != nil {
		t.Fatalf("NewKeyRing(user): %v", err)
	}
	defer userRing.Zeroize()

	emailEnc, err := userRing.Seal(ctx, crypto.ColumnAAD("user_admin", "users", "email_enc", userID.String()), []byte(email))
	if err != nil {
		t.Fatalf("Seal(email_enc): %v", err)
	}
	displayNameEnc, err := userRing.Seal(ctx, crypto.ColumnAAD("user_admin", "users", "display_name_enc", userID.String()), []byte(displayName))
	if err != nil {
		t.Fatalf("Seal(display_name_enc): %v", err)
	}
	emailBidxRes, err := bidxRing.Compute(
		crypto.BlindIndexScope{Schema: "user_admin", Table: "users", Column: "email_bidx"},
		email,
		crypto.NormalizeEmail,
	)
	if err != nil {
		t.Fatalf("Compute(email_bidx): %v", err)
	}
	if emailBidxRes.KeyVersion > math.MaxInt16 {
		t.Fatalf("blind index key version %d exceeds int16", emailBidxRes.KeyVersion)
	}
	bidxVerParam := int(emailBidxRes.KeyVersion)

	passHashEnc, err := schemaRing.Seal(ctx, crypto.ColumnAAD("user_admin", "users", "password_hash_enc", userID.String()), []byte("$argon2id$"+"v=19$m=65536,t=3,p=2$testsalt$testhash"))
	if err != nil {
		t.Fatalf("Seal(password_hash_enc): %v", err)
	}

	if _, execErr := db.Exec(ctx, `
		INSERT INTO user_admin.users (
			id, email_enc, email_bidx, bidx_key_version, display_name_enc,
			role, status, password_hash_enc
		) VALUES ($1, $2, $3, $4, $5, $6, 'ACTIVE', $7)
	`, userID, emailEnc, emailBidxRes.Bytes(), bidxVerParam, displayNameEnc, role.String(), passHashEnc); execErr != nil {
		t.Fatalf("insert user %s: %v", role, execErr)
	}

	if _, keyErr := db.Exec(ctx, `
		INSERT INTO user_admin.user_erasure_keys (user_id, wrapped_user_dek, wrap_alg, key_status)
		VALUES ($1, $2, $3, 'ACTIVE')
	`, userID, wrappedUserDEK, crypto.WrapAlgHPKEMLKEM1024P384AES256GCM); keyErr != nil {
		t.Fatalf("insert user_erasure_keys: %v", keyErr)
	}

	// Prove zero plaintext exists inside encrypted columns stored on disk.
	var storedEmail, storedName, storedPass []byte
	if queryErr := db.QueryRow(ctx, `
		SELECT email_enc, display_name_enc, password_hash_enc
		FROM user_admin.users WHERE id = $1
	`, userID).Scan(&storedEmail, &storedName, &storedPass); queryErr != nil {
		t.Fatalf("select encrypted columns: %v", queryErr)
	}
	if bytes.Contains(storedEmail, []byte(email)) ||
		bytes.Contains(storedName, []byte(displayName)) ||
		bytes.Contains(storedPass, []byte("argon2id")) {
		t.Fatal("plaintext leaked into encrypted user_admin.users columns")
	}

	return userID
}

func seedAndVerifyUsersTriggersAndSeals(
	ctx context.Context,
	t *testing.T,
	appPool *pgxpool.Pool,
	kek *crypto.KEKPrivateKey,
	schemaRing *crypto.KeyRing,
	bidxRing *crypto.BlindIndexRing,
) (adminID, playerID, scientistID, gmID uuid.UserID) {
	t.Helper()

	adminID = insertEncryptedUser(ctx, t, appPool, kek, schemaRing, bidxRing, "admin@princesspink.example", "Operator One", domain.RoleSystemAdmin)
	playerID = insertEncryptedUser(ctx, t, appPool, kek, schemaRing, bidxRing, "player@princesspink.example", "Player One", domain.RolePlayer)
	scientistID = insertEncryptedUser(ctx, t, appPool, kek, schemaRing, bidxRing, "scientist@princesspink.example", "Researcher One", domain.RoleScientist)
	gmID = insertEncryptedUser(ctx, t, appPool, kek, schemaRing, bidxRing, "gm@princesspink.example", "Game Master One", domain.RoleGameMaster)
	erasedID := insertEncryptedUser(ctx, t, appPool, kek, schemaRing, bidxRing, "erased@princesspink.example", "Former Player", domain.RolePlayer)

	// SYSTEM_ADMIN single-role exclusivity trigger: PLAYER -> SYSTEM_ADMIN and SYSTEM_ADMIN -> PLAYER must fail.
	_, err := appPool.Exec(ctx, `UPDATE user_admin.users SET role = 'SYSTEM_ADMIN' WHERE id = $1`, playerID)
	if !errors.Is(repository.MapPGError(err), domain.ErrSystemAdminRoleImmutable) {
		t.Fatalf("PLAYER -> SYSTEM_ADMIN update error = %v, want ErrSystemAdminRoleImmutable", err)
	}
	_, err = appPool.Exec(ctx, `UPDATE user_admin.users SET role = 'PLAYER' WHERE id = $1`, adminID)
	if !errors.Is(repository.MapPGError(err), domain.ErrSystemAdminRoleImmutable) {
		t.Fatalf("SYSTEM_ADMIN -> PLAYER update error = %v, want ErrSystemAdminRoleImmutable", err)
	}

	// GDPR Art. 17 DELETED tombstone CHECK + BEFORE UPDATE seal trigger.
	if _, chkErr := appPool.Exec(ctx, `UPDATE user_admin.users SET status = 'DELETED' WHERE id = $1`, erasedID); chkErr == nil {
		t.Fatal("setting status = DELETED without erased_at should violate chk_users_deleted_erased_at")
	}
	if _, sealErr := appPool.Exec(ctx, `UPDATE user_admin.users SET status = 'DELETED', erased_at = now() WHERE id = $1`, erasedID); sealErr != nil {
		t.Fatalf("seal DELETED user tombstone: %v", sealErr)
	}
	_, err = appPool.Exec(ctx, `UPDATE user_admin.users SET status = 'ACTIVE', erased_at = NULL WHERE id = $1`, erasedID)
	if !errors.Is(repository.MapPGError(err), domain.ErrUserDeletedImmutable) {
		t.Fatalf("updating DELETED tombstone error = %v, want ErrUserDeletedImmutable", err)
	}

	// GDPR Art. 17 per-user crypto-shredding CHECK + BEFORE UPDATE seal trigger.
	if _, chkErr := appPool.Exec(ctx, `UPDATE user_admin.user_erasure_keys SET key_status = 'SHREDDED', shredded_at = now() WHERE user_id = $1`, erasedID); chkErr == nil {
		t.Fatal("marking SHREDDED while wrapped_user_dek IS NOT NULL should violate CHECK")
	}
	if _, shredErr := appPool.Exec(ctx, `UPDATE user_admin.user_erasure_keys SET key_status = 'SHREDDED', wrapped_user_dek = NULL, shredded_at = now() WHERE user_id = $1`, erasedID); shredErr != nil {
		t.Fatalf("shred user_erasure_keys: %v", shredErr)
	}
	_, err = appPool.Exec(ctx, `UPDATE user_admin.user_erasure_keys SET key_status = 'ACTIVE', wrapped_user_dek = $2, shredded_at = NULL WHERE user_id = $1`, erasedID, []byte("resurrect"))
	if !errors.Is(repository.MapPGError(err), domain.ErrUserKeyShredded) {
		t.Fatalf("updating SHREDDED key error = %v, want ErrUserKeyShredded", err)
	}

	// user_admin.system_state singleton + bootstrap seal trigger.
	if _, stateErr := appPool.Exec(ctx, `
		INSERT INTO user_admin.system_state (id, bootstrap_completed_at, initial_system_admin_id, bootstrap_service_version, environment)
		VALUES (1, now(), $1, '0.1.0', 'local')
	`, adminID); stateErr != nil {
		t.Fatalf("insert system_state: %v", stateErr)
	}
	// Updating initial_gm_user_id must succeed.
	if _, nomErr := appPool.Exec(ctx, `
		UPDATE user_admin.system_state SET initial_gm_nominated_at = now(), initial_gm_user_id = $1 WHERE id = 1
	`, gmID); nomErr != nil {
		t.Fatalf("update system_state initial_gm_user_id: %v", nomErr)
	}
	// Tampering with sealed initial_system_admin_id must fail.
	_, err = appPool.Exec(ctx, `UPDATE user_admin.system_state SET initial_system_admin_id = $1 WHERE id = 1`, playerID)
	if !errors.Is(repository.MapPGError(err), domain.ErrBootstrapAlreadySealed) {
		t.Fatalf("tampering with sealed system_state error = %v, want ErrBootstrapAlreadySealed", err)
	}

	return adminID, playerID, scientistID, gmID
}

func verifyGroupMembershipAndWorkflowConstraints(
	ctx context.Context,
	t *testing.T,
	appPool *pgxpool.Pool,
	schemaRing *crypto.KeyRing,
	adminID, playerID, scientistID, gmID uuid.UserID,
) {
	t.Helper()

	groupID, err := uuid.NewGroupID()
	if err != nil {
		t.Fatalf("NewGroupID(): %v", err)
	}
	nameEnc, err := schemaRing.Seal(ctx, crypto.ColumnAAD("user_admin", "groups", "name_enc", groupID.String()), []byte("Northern Lineage Campaign"))
	if err != nil {
		t.Fatalf("Seal(group name): %v", err)
	}
	if _, execErr := appPool.Exec(ctx, `
		INSERT INTO user_admin.groups (id, name_enc, game_master_id, status)
		VALUES ($1, $2, $3, 'LOBBY')
	`, groupID, nameEnc, gmID); execErr != nil {
		t.Fatalf("insert group: %v", execErr)
	}

	// BEFORE INSERT trigger must reject SYSTEM_ADMIN and SCIENTIST in group_memberships.
	if _, adminErr := appPool.Exec(ctx, `
		INSERT INTO user_admin.group_memberships (group_id, user_id, member_role)
		VALUES ($1, $2, 'PLAYER')
	`, groupID, adminID); !errors.Is(repository.MapPGError(adminErr), domain.ErrSystemAdminRoleImmutable) {
		t.Fatalf("expected SYSTEM_ADMIN membership rejection, got %v", adminErr)
	}
	if _, sciErr := appPool.Exec(ctx, `
		INSERT INTO user_admin.group_memberships (group_id, user_id, member_role)
		VALUES ($1, $2, 'PLAYER')
	`, groupID, scientistID); !errors.Is(repository.MapPGError(sciErr), domain.ErrInvalidArgument) {
		t.Fatalf("expected SCIENTIST membership rejection, got %v", sciErr)
	}

	// Valid PLAYER membership must succeed, and duplicate active membership must fail.
	if _, joinErr := appPool.Exec(ctx, `
		INSERT INTO user_admin.group_memberships (group_id, user_id, member_role)
		VALUES ($1, $2, 'PLAYER')
	`, groupID, playerID); joinErr != nil {
		t.Fatalf("insert valid PLAYER membership: %v", joinErr)
	}
	if _, dupErr := appPool.Exec(ctx, `
		INSERT INTO user_admin.group_memberships (group_id, user_id, member_role)
		VALUES ($1, $2, 'PLAYER')
	`, groupID, playerID); !errors.Is(repository.MapPGError(dupErr), domain.ErrConflict) {
		t.Fatalf("expected duplicate membership ErrConflict, got %v", dupErr)
	}
}

func verifyAppRoleRevokeProtection(
	ctx context.Context,
	t *testing.T,
	appPool *pgxpool.Pool,
	schemaRing *crypto.KeyRing,
	adminID, playerID uuid.UserID,
) {
	t.Helper()

	// Insert append-only user_consents row, then verify UPDATE and DELETE are revoked for user_admin_app.
	var consentID uuid.UUID
	if insErr := appPool.QueryRow(ctx, `
		INSERT INTO user_admin.user_consents (user_id, purpose, granted, policy_version, policy_content_sha384, source)
		VALUES ($1, 'PRIVACY_NOTICE_ACKNOWLEDGED', true, 'v1.0.0', $2, 'SIGN_UP')
		RETURNING id
	`, playerID, strings.Repeat("a", 96)).Scan(&consentID); insErr != nil {
		t.Fatalf("insert user_consents: %v", insErr)
	}
	if _, updErr := appPool.Exec(ctx, `UPDATE user_admin.user_consents SET granted = false WHERE id = $1`, consentID); !errors.Is(repository.MapPGError(updErr), domain.ErrPermissionDenied) {
		t.Fatalf("UPDATE user_consents as user_admin_app error = %v, want ErrPermissionDenied", updErr)
	}
	if _, delErr := appPool.Exec(ctx, `DELETE FROM user_admin.user_consents WHERE id = $1`, consentID); !errors.Is(repository.MapPGError(delErr), domain.ErrPermissionDenied) {
		t.Fatalf("DELETE user_consents as user_admin_app error = %v, want ErrPermissionDenied", delErr)
	}

	// Insert audit_logs row, then verify UPDATE and DELETE are revoked for user_admin_app.
	recorder, err := repository.NewAuditRecorder(schemaRing, "0.1.0")
	if err != nil {
		t.Fatalf("NewAuditRecorder(): %v", err)
	}
	corrID, err := uuid.NewCorrelationID()
	if err != nil {
		t.Fatalf("NewCorrelationID(): %v", err)
	}
	auditID, err := recorder.Record(ctx, appPool, domain.AuditEntry{
		Action:        "CONSENT_RECORDED",
		TargetType:    "user_consent",
		CorrelationID: corrID,
		Metadata:      map[string]any{"purpose": domain.ConsentPurposePrivacyNoticeAcknowledged, "granted": true},
	})
	if err != nil {
		t.Fatalf("recorder.Record(): %v", err)
	}
	if _, updErr := appPool.Exec(ctx, `UPDATE user_admin.audit_logs SET action = 'TAMPERED' WHERE id = $1`, auditID); !errors.Is(repository.MapPGError(updErr), domain.ErrPermissionDenied) {
		t.Fatalf("UPDATE audit_logs as user_admin_app error = %v, want ErrPermissionDenied", updErr)
	}
	if _, delErr := appPool.Exec(ctx, `DELETE FROM user_admin.audit_logs WHERE id = $1`, auditID); !errors.Is(repository.MapPGError(delErr), domain.ErrPermissionDenied) {
		t.Fatalf("DELETE audit_logs as user_admin_app error = %v, want ErrPermissionDenied", delErr)
	}

	// Verify REVOKE DELETE on system_state, user_bans, encryption_keys, user_erasure_keys, gdpr_requests
	// and REVOKE INSERT on schema_migrations.
	if _, migErr := appPool.Exec(ctx, `INSERT INTO user_admin.schema_migrations (version) VALUES (999)`); !errors.Is(repository.MapPGError(migErr), domain.ErrPermissionDenied) {
		t.Fatalf("INSERT schema_migrations as user_admin_app error = %v, want ErrPermissionDenied", migErr)
	}

	banID, err := uuid.NewV7()
	if err != nil {
		t.Fatalf("NewV7(banID): %v", err)
	}
	reasonEnc, err := schemaRing.Seal(ctx, crypto.ColumnAAD("user_admin", "user_bans", "reason_enc", banID.String()), []byte("policy violation"))
	if err != nil {
		t.Fatalf("Seal(ban reason): %v", err)
	}
	if _, banErr := appPool.Exec(ctx, `
		INSERT INTO user_admin.user_bans (id, user_id, banned_by_admin_id, prior_role, reason_enc)
		VALUES ($1, $2, $3, 'PLAYER', $4)
	`, banID, playerID, adminID, reasonEnc); banErr != nil {
		t.Fatalf("insert user_bans: %v", banErr)
	}

	var gdprID uuid.UUID
	if gdprErr := appPool.QueryRow(ctx, `
		INSERT INTO user_admin.gdpr_requests (user_id, request_type, status, requested_by_actor_id)
		VALUES ($1, 'ACCESS_EXPORT', 'PENDING', $1)
		RETURNING id
	`, playerID).Scan(&gdprID); gdprErr != nil {
		t.Fatalf("insert gdpr_requests: %v", gdprErr)
	}

	deleteProbes := map[string]string{
		"system_state":      `DELETE FROM user_admin.system_state WHERE id = 1`,
		"user_bans":         fmt.Sprintf(`DELETE FROM user_admin.user_bans WHERE id = '%s'`, banID),
		"encryption_keys":   `DELETE FROM user_admin.encryption_keys WHERE key_version = 1`,
		"user_erasure_keys": fmt.Sprintf(`DELETE FROM user_admin.user_erasure_keys WHERE user_id = '%s'`, playerID),
		"gdpr_requests":     fmt.Sprintf(`DELETE FROM user_admin.gdpr_requests WHERE id = '%s'`, gdprID),
	}
	for table, query := range deleteProbes {
		if _, delErr := appPool.Exec(ctx, query); !errors.Is(repository.MapPGError(delErr), domain.ErrPermissionDenied) {
			t.Fatalf("DELETE %s as user_admin_app error = %v, want ErrPermissionDenied", table, delErr)
		}
	}
}

func verifyReturningOldNewZeroPIIAudit(
	ctx context.Context,
	t *testing.T,
	appPool *pgxpool.Pool,
	schemaRing *crypto.KeyRing,
	adminID, playerID uuid.UserID,
) {
	t.Helper()

	recorder, err := repository.NewAuditRecorder(schemaRing, "0.1.0")
	if err != nil {
		t.Fatalf("NewAuditRecorder(): %v", err)
	}
	corrID, err := uuid.NewCorrelationID()
	if err != nil {
		t.Fatalf("NewCorrelationID(): %v", err)
	}
	actorRole := domain.RoleSystemAdmin
	targetID := playerID.UUID()

	// Confirm raw PII fails closed before touching PostgreSQL.
	_, err = recorder.Record(ctx, appPool, domain.AuditEntry{
		ActorUserID:   &adminID,
		ActorRole:     &actorRole,
		Action:        "USER_PROFILE_UPDATED",
		TargetType:    "user",
		TargetID:      &targetID,
		CorrelationID: corrID,
		Metadata:      map[string]any{"email": "leak@princesspink.example"},
	})
	if !errors.Is(err, domain.ErrAuditPIIDetected) {
		t.Fatalf("expected ErrAuditPIIDetected for raw email in audit metadata, got %v", err)
	}

	type userGovState struct {
		role   string
		status string
	}

	var auditID uuid.UUID
	if txErr := repository.WithTx(ctx, appPool, pgx.ReadCommitted, func(txCtx context.Context, tx pgx.Tx) error {
		id, snap, recErr := repository.RecordReturningOldNew(
			txCtx,
			recorder,
			tx,
			domain.AuditEntry{
				ActorUserID:   &adminID,
				ActorRole:     &actorRole,
				Action:        "USER_ROLE_PROMOTED",
				TargetType:    "user",
				TargetID:      &targetID,
				CorrelationID: corrID,
				Metadata:      map[string]any{"reason_code": "INITIAL_GM_NOMINATION"},
			},
			func(mCtx context.Context, mTx pgx.Tx) (repository.OldNewSnapshot[userGovState], error) {
				var s repository.OldNewSnapshot[userGovState]
				scanErr := mTx.QueryRow(mCtx, `
					UPDATE user_admin.users
					SET role = 'GAME_MASTER', updated_at = now()
					WHERE id = $1
					RETURNING OLD.role, OLD.status, NEW.role, NEW.status
				`, playerID).Scan(&s.Old.role, &s.Old.status, &s.New.role, &s.New.status)
				return s, repository.MapPGError(scanErr)
			},
			func(s userGovState) map[string]any {
				return map[string]any{
					"role":   s.role,
					"status": s.status,
				}
			},
		)
		if recErr != nil {
			return recErr
		}
		if snap.Old.role != "PLAYER" || snap.New.role != "GAME_MASTER" {
			return fmt.Errorf("unexpected PG 19 RETURNING OLD/NEW snapshot: %+v", snap)
		}
		auditID = id
		return nil
	}); txErr != nil {
		t.Fatalf("RecordReturningOldNew() failed: %v", txErr)
	}

	var oldEnc, newEnc, metaEnc []byte
	if selErr := appPool.QueryRow(ctx, `
		SELECT old_state_enc, new_state_enc, metadata_enc
		FROM user_admin.audit_logs WHERE id = $1
	`, auditID).Scan(&oldEnc, &newEnc, &metaEnc); selErr != nil {
		t.Fatalf("select audit_logs row: %v", selErr)
	}

	// Verify zero plaintext appears inside raw BYTEA columns.
	for col, blob := range map[string][]byte{"old_state_enc": oldEnc, "new_state_enc": newEnc, "metadata_enc": metaEnc} {
		if bytes.Contains(blob, []byte("PLAYER")) || bytes.Contains(blob, []byte("GAME_MASTER")) || bytes.Contains(blob, []byte("INITIAL_GM")) {
			t.Fatalf("plaintext found in encrypted audit column %s", col)
		}
		if _, envErr := crypto.InspectEnvelope(blob); envErr != nil {
			t.Fatalf("audit column %s is not a valid ppenc1 envelope: %v", col, envErr)
		}
	}

	opened, err := recorder.OpenStates(ctx, auditID, oldEnc, newEnc, metaEnc)
	if err != nil {
		t.Fatalf("OpenStates() failed: %v", err)
	}
	if opened.OldState["role"] != "PLAYER" || opened.NewState["role"] != "GAME_MASTER" || opened.Metadata["reason_code"] != "INITIAL_GM_NOMINATION" {
		t.Fatalf("unexpected decrypted audit states: %+v", opened)
	}

	// Row-bound AAD must reject opening ciphertexts under a different audit row ID.
	otherID, err := uuid.NewV7()
	if err != nil {
		t.Fatalf("NewV7(otherID): %v", err)
	}
	if _, swapErr := recorder.OpenStates(ctx, otherID, oldEnc, newEnc, metaEnc); !errors.Is(swapErr, crypto.ErrCiphertextTampered) {
		t.Fatalf("expected ErrCiphertextTampered on row-ID swap, got %v", swapErr)
	}
}

func verifyTransactionalOutboxRelay(
	ctx context.Context,
	t *testing.T,
	appPool *pgxpool.Pool,
	schemaRing *crypto.KeyRing,
	natsURL string,
	userID uuid.UserID,
) {
	t.Helper()

	nc, js, err := outbox.ConnectNATS(
		sharedcfg.EnvironmentLocal,
		sharedcfg.NATSConfig{
			URL:            natsURL,
			ConnectTimeout: 5 * time.Second,
			ReconnectWait:  time.Second,
			DrainTimeout:   10 * time.Second,
			MaxReconnects:  5,
			TLSMinVersion:  "1.3",
		},
		sharedcfg.EncryptionConfig{AEADAlgorithm: sharedcfg.AEADAlgorithmAES256GCM, TLSRequirePQ: true},
		nil,
	)
	if err != nil {
		t.Fatalf("ConnectNATS(): %v", err)
	}
	defer nc.Close()

	stream, err := outbox.EnsureGovernanceStream(ctx, js, outbox.DefaultGovernanceStreamName, 1)
	if err != nil {
		t.Fatalf("EnsureGovernanceStream(): %v", err)
	}

	consumer, err := stream.CreateOrUpdateConsumer(ctx, jetstream.ConsumerConfig{
		Durable:       "it-outbox-verifier",
		AckPolicy:     jetstream.AckExplicitPolicy,
		FilterSubject: "user.registered",
	})
	if err != nil {
		t.Fatalf("CreateOrUpdateConsumer(): %v", err)
	}

	store, err := repository.NewOutboxStore(appPool, schemaRing)
	if err != nil {
		t.Fatalf("NewOutboxStore(): %v", err)
	}
	pub, err := outbox.NewJetStreamPublisher(js, nil)
	if err != nil {
		t.Fatalf("NewJetStreamPublisher(): %v", err)
	}
	relay, err := outbox.NewRelay(store, pub, svccfg.OutboxConfig{
		PollInterval:   50 * time.Millisecond,
		BatchSize:      20,
		PublishTimeout: 5 * time.Second,
		StreamName:     outbox.DefaultGovernanceStreamName,
	}, nil, nil)
	if err != nil {
		t.Fatalf("NewRelay(): %v", err)
	}

	eventID, err := uuid.NewV7()
	if err != nil {
		t.Fatalf("NewV7(): %v", err)
	}
	corrID, err := uuid.NewCorrelationID()
	if err != nil {
		t.Fatalf("NewCorrelationID(): %v", err)
	}

	registeredEvent := &useradminv1.UserRegisteredEvent{
		UserId: &commonv1.Uuid{Value: userID.String()},
		Role:   commonv1.Role_ROLE_PLAYER,
		Status: commonv1.AccountStatus_ACCOUNT_STATUS_ACTIVE,
	}
	anyPayload, err := anypb.New(registeredEvent)
	if err != nil {
		t.Fatalf("anypb.New(UserRegisteredEvent): %v", err)
	}

	envelope := &commonv1.EventEnvelope{
		EventId:         &commonv1.Uuid{Value: eventID.String()},
		Subject:         "user.registered",
		OccurredAt:      timestamppb.New(time.Now().UTC()),
		CorrelationId:   &commonv1.Uuid{Value: corrID.String()},
		ProducerService: "user-admin",
		ServiceVersion:  "0.1.0",
		SchemaVersion:   "v1",
		Payload:         anyPayload,
	}
	rawEnvelope, err := proto.Marshal(envelope)
	if err != nil {
		t.Fatalf("proto.Marshal(EventEnvelope): %v", err)
	}

	if txErr := repository.WithTx(ctx, appPool, pgx.ReadCommitted, func(txCtx context.Context, tx pgx.Tx) error {
		_, enqErr := store.Enqueue(txCtx, tx, domain.OutboxEvent{
			ID:      eventID,
			Subject: "user.registered",
			Payload: rawEnvelope,
			Headers: map[string]string{
				logging.HeaderCorrelationID: corrID.String(),
			},
		})
		return enqErr
	}); txErr != nil {
		t.Fatalf("Enqueue outbox event: %v", txErr)
	}

	// Prove zero plaintext payload is stored in user_admin.outbox_events.payload_enc.
	var storedPayloadEnc []byte
	if selErr := appPool.QueryRow(ctx, `SELECT payload_enc FROM user_admin.outbox_events WHERE id = $1`, eventID).Scan(&storedPayloadEnc); selErr != nil {
		t.Fatalf("select outbox payload_enc: %v", selErr)
	}
	if bytes.Contains(storedPayloadEnc, []byte("user.registered")) || bytes.Contains(storedPayloadEnc, []byte(userID.String())) {
		t.Fatal("plaintext leaked into user_admin.outbox_events.payload_enc")
	}

	if startErr := relay.Start(ctx); startErr != nil {
		t.Fatalf("relay.Start(): %v", startErr)
	}
	relay.Notify()

	msg, err := consumer.Next(jetstream.FetchMaxWait(10 * time.Second))
	if err != nil {
		t.Fatalf("consumer.Next(): %v", err)
	}
	if ackErr := msg.Ack(); ackErr != nil {
		t.Fatalf("msg.Ack(): %v", ackErr)
	}

	var received commonv1.EventEnvelope
	if unmarshalErr := proto.Unmarshal(msg.Data(), &received); unmarshalErr != nil {
		t.Fatalf("proto.Unmarshal received EventEnvelope: %v", unmarshalErr)
	}
	if received.GetEventId().GetValue() != eventID.String() {
		t.Fatalf("received EventId = %q, want %q", received.GetEventId().GetValue(), eventID.String())
	}
	if gotCorr := msg.Headers().Get(logging.HeaderCorrelationID); gotCorr != corrID.String() {
		t.Fatalf("propagated X-Correlation-ID = %q, want %q", gotCorr, corrID.String())
	}
	if gotMsgID := msg.Headers().Get(nats.MsgIdHdr); gotMsgID != eventID.String() {
		t.Fatalf("Nats-Msg-Id = %q, want %q", gotMsgID, eventID.String())
	}

	// Confirm outbox row was marked published_at IS NOT NULL.
	// consumer.Next() can return as soon as JetStream stores the message,
	// before the background RelayBatch goroutine executes UPDATE published_at
	// and commits its PostgreSQL transaction.
	deadline := time.Now().Add(10 * time.Second)
	ticker := time.NewTicker(25 * time.Millisecond)
	defer ticker.Stop()

	var publishedAt *time.Time
	for {
		if pubErr := appPool.QueryRow(ctx, `SELECT published_at FROM user_admin.outbox_events WHERE id = $1`, eventID).Scan(&publishedAt); pubErr != nil {
			t.Fatalf("select published_at: %v", pubErr)
		}
		if publishedAt != nil {
			break
		}
		if !time.Now().Before(deadline) {
			t.Fatal("expected published_at to be populated after JetStream relay")
		}
		select {
		case <-ctx.Done():
			t.Fatalf("context canceled waiting for outbox published_at: %v", ctx.Err())
		case <-ticker.C:
		}
	}

	shutCtx, shutCancel := context.WithTimeout(ctx, 5*time.Second)
	defer shutCancel()
	if shutErr := relay.Shutdown(shutCtx); shutErr != nil {
		t.Fatalf("relay.Shutdown(): %v", shutErr)
	}
}

func mustDecodeHex(t *testing.T, s string) []byte {
	t.Helper()
	if len(s)%2 != 0 {
		t.Fatalf("odd hex length %d", len(s))
	}
	out := make([]byte, len(s)/2)
	for i := range len(out) {
		v, err := strconv.ParseUint(s[2*i:2*i+2], 16, 8)
		if err != nil {
			t.Fatalf("decode hex: %v", err)
		}
		out[i] = byte(v)
	}
	return out
}
