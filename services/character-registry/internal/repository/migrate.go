// SPDX-License-Identifier: BSD-3-Clause

package repository

import (
	"cmp"
	"context"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	sharedcfg "github.com/ladrost/princesspink/libs/config"
	"github.com/ladrost/princesspink/libs/crypto"
	"github.com/ladrost/princesspink/libs/uuid"
	"github.com/ladrost/princesspink/services/character-registry/internal/domain"
)

const (
	// Deterministic 64-bit advisory lock key ("pp_cr_mg") preventing
	// concurrent `character-registry migrate` executions.
	migrateAdvisoryLockKey int64 = 0x70705f63725f6d67

	minPostgresVersionNum = 190000
)

//go:embed migrations/*.sql
var migrationFS embed.FS

// PostgresBaseline summarizes the PostgreSQL 19+ runtime configuration
// verified before running migrations or serving traffic (ADR-0001).
type PostgresBaseline struct {
	DataChecksums    string
	IOMethod         string
	ServerVersionNum int
}

// MigrationReport summarizes an idempotent `character-registry migrate` execution.
type MigrationReport struct {
	Baseline        PostgresBaseline
	AppliedVersions []int64
	ActiveSchemaKey SchemaKeyRecord
}

type migrationFile struct {
	name    string
	sql     string
	version int64
}

type clusterBaselineProbe struct {
	checksums  string
	ioMethod   string
	rawUUID    string
	versionNum int
}

// VerifyPostgresBaseline confirms PostgreSQL 19+ (`server_version_num >= 190000`),
// `data_checksums = on`, non-`io_uring` AIO (`io_method != 'io_uring'`), and
// working native `uuidv7()` support (ADR-0001, ADR-0024).
func VerifyPostgresBaseline(ctx context.Context, db DBTX) (PostgresBaseline, error) {
	if db == nil {
		return PostgresBaseline{}, fmt.Errorf("%w: database handle is nil", domain.ErrInvalidArgument)
	}

	const probeSQL = `
		SELECT
			current_setting('server_version_num')::int,
			current_setting('data_checksums'),
			current_setting('io_method'),
			uuidv7()::text
	`

	var probe clusterBaselineProbe
	if err := db.QueryRow(ctx, probeSQL).Scan(
		&probe.versionNum,
		&probe.checksums,
		&probe.ioMethod,
		&probe.rawUUID,
	); err != nil {
		return PostgresBaseline{}, fmt.Errorf("verify postgresql 19+ baseline: %w", mapPGError(err))
	}
	return validateClusterBaselineProbe(probe)
}

func validateClusterBaselineProbe(probe clusterBaselineProbe) (PostgresBaseline, error) {
	var violations []error
	if probe.versionNum < minPostgresVersionNum {
		violations = append(violations, fmt.Errorf(
			"%w: PostgreSQL 19+ (server_version_num >= %d) is required, got %d (ADR-0001)",
			domain.ErrFailedPrecondition, minPostgresVersionNum, probe.versionNum,
		))
	}
	if !strings.EqualFold(strings.TrimSpace(probe.checksums), "on") {
		violations = append(violations, fmt.Errorf(
			"%w: PostgreSQL data_checksums must be 'on', got %q (ADR-0001, ADR-0017)",
			domain.ErrFailedPrecondition, probe.checksums,
		))
	}
	if strings.EqualFold(strings.TrimSpace(probe.ioMethod), "io_uring") {
		violations = append(violations, fmt.Errorf(
			"%w: PostgreSQL io_method='io_uring' is forbidden (Azure Database for PostgreSQL Flexible Server requires worker I/O; ADR-0001)",
			domain.ErrFailedPrecondition,
		))
	}
	parsedUUID, err := uuid.ParseNonNil(probe.rawUUID)
	if err != nil || !parsedUUID.IsV7() {
		violations = append(violations, fmt.Errorf(
			"%w: native PostgreSQL uuidv7() returned invalid UUIDv7 %q",
			domain.ErrFailedPrecondition, probe.rawUUID,
		))
	}
	if len(violations) > 0 {
		return PostgresBaseline{}, errors.Join(violations...)
	}

	return PostgresBaseline{
		ServerVersionNum: probe.versionNum,
		DataChecksums:    probe.checksums,
		IOMethod:         probe.ioMethod,
	}, nil
}

// Migrate executes pre-flight PostgreSQL 19+ verification, validates both
// isolated Root KEKs (CHARACTER_REGISTRY_KEK_FILE and SQLITE_GAMETES_KEK_FILE),
// applies all pending embedded forward-only character_registry.* SQL
// migrations idempotently under an advisory lock, and initializes
// character_registry.encryption_keys (ADR-0001, ADR-0017, ADR-0024).
func Migrate(
	ctx context.Context,
	pool *pgxpool.Pool,
	registryEnc sharedcfg.EncryptionConfig,
	gametesEnc sharedcfg.EncryptionConfig,
	logger *slog.Logger,
) (MigrationReport, error) {
	if pool == nil {
		return MigrationReport{}, fmt.Errorf("%w: postgres pool is nil", domain.ErrInvalidArgument)
	}
	return runMigrate(ctx, func(lockCtx context.Context, l *slog.Logger, fn func(conn txBeginner) error) error {
		return withMigrationAdvisoryLock(lockCtx, pool, l, func(conn *pgxpool.Conn) error {
			return fn(conn)
		})
	}, registryEnc, gametesEnc, logger)
}

func runMigrate(
	ctx context.Context,
	withLock func(ctx context.Context, logger *slog.Logger, fn func(conn txBeginner) error) error,
	registryEnc sharedcfg.EncryptionConfig,
	gametesEnc sharedcfg.EncryptionConfig,
	logger *slog.Logger,
) (MigrationReport, error) {
	if withLock == nil {
		return MigrationReport{}, fmt.Errorf("%w: lock runner is nil", domain.ErrInvalidArgument)
	}
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}

	registryKEK, err := DeriveRegistryKEK(registryEnc)
	if err != nil {
		return MigrationReport{}, err
	}

	if _, gErr := DeriveGametesKEK(gametesEnc); gErr != nil {
		return MigrationReport{}, gErr
	}

	migrations, err := loadEmbeddedMigrations()
	if err != nil {
		return MigrationReport{}, err
	}

	var report MigrationReport
	lockErr := withLock(ctx, logger, func(conn txBeginner) error {
		baseline, err := VerifyPostgresBaseline(ctx, conn)
		if err != nil {
			return err
		}
		logger.InfoContext(ctx, "verified postgresql 19+ baseline",
			slog.Int("server_version_num", baseline.ServerVersionNum),
			slog.String("data_checksums", baseline.DataChecksums),
			slog.String("io_method", baseline.IOMethod),
		)
		report.Baseline = baseline

		applied, err := ensureAndLoadAppliedMigrations(ctx, conn)
		if err != nil {
			return err
		}

		for _, m := range migrations {
			if applied[m.version] {
				continue
			}
			if applyErr := applySingleMigration(ctx, conn, m); applyErr != nil {
				return applyErr
			}
			report.AppliedVersions = append(report.AppliedVersions, m.version)
			logger.InfoContext(ctx, "applied character_registry migration",
				slog.Int64("migration_version", m.version),
				slog.String("migration_file", m.name),
			)
		}

		activeKey, keyErr := ensureActiveSchemaDEK(ctx, conn, registryKEK, registryEnc.AEADAlgorithm)
		if keyErr != nil {
			return keyErr
		}
		report.ActiveSchemaKey = activeKey
		return nil
	})
	if lockErr != nil {
		return MigrationReport{}, lockErr
	}

	logger.InfoContext(ctx, "verified active character_registry encryption key",
		slog.Uint64("key_version", uint64(report.ActiveSchemaKey.KeyVersion)),
		slog.String("wrap_alg", report.ActiveSchemaKey.WrapAlg),
		slog.String("aead_alg", report.ActiveSchemaKey.AEADAlg.String()),
		slog.String("status", string(report.ActiveSchemaKey.Status)),
	)
	return report, nil
}

type migrationLock struct {
	conn   *pgxpool.Conn
	logger *slog.Logger
}

func (l migrationLock) release(ctx context.Context) {
	unlockCtx := context.WithoutCancel(ctx)
	if _, unlockErr := l.conn.Exec(unlockCtx, `SELECT pg_advisory_unlock($1)`, migrateAdvisoryLockKey); unlockErr != nil {
		l.logger.WarnContext(unlockCtx, "failed to release migration advisory lock", slog.String("error", unlockErr.Error()))
	}
	l.conn.Release()
}

func withMigrationAdvisoryLock(
	ctx context.Context,
	pool *pgxpool.Pool,
	logger *slog.Logger,
	fn func(conn *pgxpool.Conn) error,
) error {
	conn, err := pool.Acquire(ctx)
	if err != nil {
		return fmt.Errorf("acquire connection for migration lock: %w", mapPGError(err))
	}
	if _, lockErr := conn.Exec(ctx, `SELECT pg_advisory_lock($1)`, migrateAdvisoryLockKey); lockErr != nil {
		conn.Release()
		return fmt.Errorf("acquire migration advisory lock: %w", lockErr)
	}
	lock := migrationLock{conn: conn, logger: logger}
	defer lock.release(ctx)
	return fn(conn)
}

func ensureAndLoadAppliedMigrations(ctx context.Context, conn DBTX) (map[int64]bool, error) {
	if err := ensureMigrationLedger(ctx, conn); err != nil {
		return nil, err
	}
	return loadAppliedMigrations(ctx, conn)
}

func applySingleMigration(ctx context.Context, conn txBeginner, m migrationFile) error {
	return withTx(ctx, conn, pgx.ReadCommitted, func(txCtx context.Context, tx pgx.Tx) error {
		// Ensure GiST operator classes (relocated btree_gist in character_registry or public)
		// resolve identically for both migrator and superuser test sessions.
		if _, err := tx.Exec(txCtx, `SET LOCAL search_path = character_registry, public`); err != nil {
			return fmt.Errorf("configure migration search_path for v%d: %w", m.version, err)
		}
		if _, err := tx.Exec(txCtx, m.sql); err != nil {
			return fmt.Errorf("apply migration v%d (%s): %w", m.version, m.name, err)
		}
		const recordSQL = `INSERT INTO character_registry.schema_migrations (version) VALUES ($1) ON CONFLICT (version) DO NOTHING`
		if _, err := tx.Exec(txCtx, recordSQL, m.version); err != nil {
			return fmt.Errorf("record migration v%d (%s): %w", m.version, m.name, err)
		}
		return nil
	})
}

func ensureMigrationLedger(ctx context.Context, db DBTX) error {
	const createLedgerSQL = `
		DO $$
		BEGIN
			IF NOT EXISTS (SELECT 1 FROM pg_namespace WHERE nspname = 'character_registry') THEN
				CREATE SCHEMA character_registry;
			END IF;
		END
		$$;

		CREATE TABLE IF NOT EXISTS character_registry.schema_migrations (
			version    BIGINT      PRIMARY KEY,
			applied_at TIMESTAMPTZ NOT NULL DEFAULT now()
		);
	`
	if _, err := db.Exec(ctx, createLedgerSQL); err != nil {
		return fmt.Errorf("ensure character_registry.schema_migrations: %w", mapPGError(err))
	}
	return nil
}

func loadAppliedMigrations(ctx context.Context, db DBTX) (map[int64]bool, error) {
	rows, err := db.Query(ctx, `SELECT version FROM character_registry.schema_migrations ORDER BY version ASC`)
	if err != nil {
		return nil, fmt.Errorf("query character_registry.schema_migrations: %w", mapPGError(err))
	}
	defer rows.Close()

	applied := make(map[int64]bool)
	for rows.Next() {
		var v int64
		if scanErr := rows.Scan(&v); scanErr != nil {
			return nil, fmt.Errorf("scan character_registry.schema_migrations version: %w", scanErr)
		}
		applied[v] = true
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate character_registry.schema_migrations: %w", err)
	}
	return applied, nil
}

func loadEmbeddedMigrations() ([]migrationFile, error) {
	entries, err := fs.ReadDir(migrationFS, "migrations")
	if err != nil {
		return nil, fmt.Errorf("read embedded migrations directory: %w", err)
	}

	migrations := make([]migrationFile, 0, len(entries))
	versionsSeen := make(map[int64]string, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".sql") {
			continue
		}
		m, readErr := readEmbeddedMigration(path.Join("migrations", entry.Name()))
		if readErr != nil {
			return nil, readErr
		}
		if existing, exists := versionsSeen[m.version]; exists {
			return nil, fmt.Errorf("%w: duplicate migration version %d (%s and %s)", domain.ErrInvalidArgument, m.version, existing, m.name)
		}
		versionsSeen[m.version] = m.name
		migrations = append(migrations, m)
	}

	slices.SortFunc(migrations, func(left, right migrationFile) int {
		return cmp.Compare(left.version, right.version)
	})
	return migrations, nil
}

func readEmbeddedMigration(filePath string) (migrationFile, error) {
	base := path.Base(filePath)
	prefix, _, found := strings.Cut(base, "_")
	if !found {
		return migrationFile{}, fmt.Errorf("%w: migration file %q must start with <version>_", domain.ErrInvalidArgument, base)
	}
	version, err := strconv.ParseInt(prefix, 10, 64)
	if err != nil || version <= 0 {
		return migrationFile{}, fmt.Errorf("%w: invalid migration version prefix in %q", domain.ErrInvalidArgument, base)
	}

	raw, err := fs.ReadFile(migrationFS, filePath)
	if err != nil {
		return migrationFile{}, fmt.Errorf("read embedded migration %s: %w", filePath, err)
	}
	if strings.TrimSpace(string(raw)) == "" {
		return migrationFile{}, fmt.Errorf("%w: embedded migration %s is empty", domain.ErrInvalidArgument, base)
	}

	return migrationFile{
		version: version,
		name:    base,
		sql:     string(raw),
	}, nil
}

// VerifyEncryptionReady verifies the PostgreSQL 19+ baseline, loads the
// character_registry.encryption_keys ring using registryKEK, and confirms both
// KEKs can wrap/unwrap DEKs before runtime traffic is accepted.
func VerifyEncryptionReady(
	ctx context.Context,
	pool *pgxpool.Pool,
	registryKEK *crypto.KEKPrivateKey,
) (*crypto.KeyRing, error) {
	if pool == nil {
		return nil, fmt.Errorf("%w: postgres pool is nil", domain.ErrInvalidArgument)
	}
	if _, err := VerifyPostgresBaseline(ctx, pool); err != nil {
		return nil, err
	}
	ring, err := LoadKeyRing(ctx, pool, registryKEK)
	if err != nil {
		return nil, errors.Join(domain.ErrFailedPrecondition, err)
	}
	return ring, nil
}
