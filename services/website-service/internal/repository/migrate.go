// SPDX-License-Identifier: BSD-3-Clause

package repository

import (
	"cmp"
	"context"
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
	"github.com/ladrost/princesspink/libs/uuid"
	"github.com/ladrost/princesspink/services/website-service/internal/domain"
)

const (
	minPostgresVersionNum = 190000

	// Deterministic 64-bit PostgreSQL advisory lock identifier serializing
	// concurrent `website-service migrate` Jobs safely.
	migrateAdvisoryLockKey int64 = 0x70705f77735f6d67 // "pp_ws_mg"
)

// PostgresBaseline captures verified PostgreSQL 19+ server guardrails inspected
// by [VerifyPostgresBaseline] before executing migrations (ADR-0001, ADR-0017).
type PostgresBaseline struct {
	// DataChecksums is the cluster's data_checksums setting (must be "on").
	DataChecksums string

	// IOMethod is PostgreSQL 19's configured io_method (must not be "io_uring").
	IOMethod string

	// ServerVersionNum is PostgreSQL's integer server_version_num (>= 190000).
	ServerVersionNum int
}

// MigrationReport summarizes an idempotent [Migrate] execution.
type MigrationReport struct {
	// AppliedVersions lists migration version numbers newly applied in this run.
	AppliedVersions []int64

	// Baseline records the verified PostgreSQL 19+ cluster properties.
	Baseline PostgresBaseline

	// ActiveSchemaKey describes the verified ACTIVE entry in website.encryption_keys.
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

// VerifyPostgresBaseline enforces ADR-0001 and ADR-0017 PostgreSQL 19+
// pre-flight requirements: server_version_num >= 190000, native SELECT uuidv7(),
// data_checksums = on, and io_method <> 'io_uring'.
func VerifyPostgresBaseline(ctx context.Context, db DBTX) (PostgresBaseline, error) {
	if db == nil {
		return PostgresBaseline{}, fmt.Errorf("%w: database handle is nil", domain.ErrInvalidArgument)
	}

	probe, err := queryClusterBaselineProbe(ctx, db)
	if err != nil {
		return PostgresBaseline{}, err
	}
	return validateClusterBaselineProbe(probe)
}

func queryClusterBaselineProbe(ctx context.Context, db DBTX) (clusterBaselineProbe, error) {
	const preflightSQL = `
		SELECT
			current_setting('server_version_num')::int,
			current_setting('data_checksums'),
			current_setting('io_method'),
			uuidv7()::text
	`
	var probe clusterBaselineProbe
	if err := db.QueryRow(ctx, preflightSQL).Scan(&probe.versionNum, &probe.checksums, &probe.ioMethod, &probe.rawUUID); err != nil {
		return clusterBaselineProbe{}, fmt.Errorf("postgresql 19+ baseline pre-flight query failed: %w", err)
	}
	return probe, nil
}

func validateClusterBaselineProbe(probe clusterBaselineProbe) (PostgresBaseline, error) {
	switch {
	case probe.versionNum < minPostgresVersionNum:
		return PostgresBaseline{}, fmt.Errorf(
			"%w: PostgreSQL 19+ (server_version_num >= %d) is required, got %d (ADR-0001)",
			domain.ErrFailedPrecondition, minPostgresVersionNum, probe.versionNum,
		)
	case !strings.EqualFold(strings.TrimSpace(probe.checksums), "on"):
		return PostgresBaseline{}, fmt.Errorf(
			"%w: PostgreSQL data_checksums must be 'on', got %q (ADR-0001, ADR-0017)",
			domain.ErrFailedPrecondition, probe.checksums,
		)
	case strings.EqualFold(strings.TrimSpace(probe.ioMethod), "io_uring"):
		return PostgresBaseline{}, fmt.Errorf(
			"%w: PostgreSQL io_method='io_uring' is forbidden (Azure Database for PostgreSQL Flexible Server requires worker I/O; ADR-0001)",
			domain.ErrFailedPrecondition,
		)
	}

	parsedUUID, err := uuid.ParseNonNil(probe.rawUUID)
	if err != nil || !parsedUUID.IsV7() {
		return PostgresBaseline{}, fmt.Errorf(
			"%w: native PostgreSQL uuidv7() returned invalid UUIDv7 %q",
			domain.ErrFailedPrecondition, probe.rawUUID,
		)
	}

	return PostgresBaseline{
		ServerVersionNum: probe.versionNum,
		DataChecksums:    probe.checksums,
		IOMethod:         probe.ioMethod,
	}, nil
}

// Migrate executes pre-flight PostgreSQL 19+ verification, applies all pending
// embedded forward-only website.* SQL migrations idempotently under a
// PostgreSQL advisory lock, and initializes website.encryption_keys from
// WEBSITE_KEK_FILE (ADR-0001, ADR-0013, ADR-0017, ADR-0024).
func Migrate(
	ctx context.Context,
	pool *pgxpool.Pool,
	encCfg sharedcfg.EncryptionConfig,
	logger *slog.Logger,
) (MigrationReport, error) {
	if pool == nil {
		return MigrationReport{}, fmt.Errorf("%w: postgres pool is nil", domain.ErrInvalidArgument)
	}
	return runMigrate(ctx, func(lockCtx context.Context, l *slog.Logger, fn func(conn txBeginner) error) error {
		return withMigrationAdvisoryLock(lockCtx, pool, l, func(conn *pgxpool.Conn) error {
			return fn(conn)
		})
	}, encCfg, logger)
}

func runMigrate(
	ctx context.Context,
	withLock func(ctx context.Context, logger *slog.Logger, fn func(conn txBeginner) error) error,
	encCfg sharedcfg.EncryptionConfig,
	logger *slog.Logger,
) (MigrationReport, error) {
	if withLock == nil {
		return MigrationReport{}, fmt.Errorf("%w: lock runner is nil", domain.ErrInvalidArgument)
	}
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}

	kek, err := DeriveKEK(encCfg)
	if err != nil {
		return MigrationReport{}, err
	}

	migrations, err := loadEmbeddedMigrations()
	if err != nil {
		return MigrationReport{}, err
	}

	var report MigrationReport
	lockErr := withLock(ctx, logger, func(conn txBeginner) error {
		baseline, applied, prepErr := prepareMigrationSession(ctx, conn, logger)
		if prepErr != nil {
			return prepErr
		}
		report.Baseline = baseline

		for _, m := range migrations {
			if applied[m.version] {
				continue
			}
			if applyErr := applySingleMigration(ctx, conn, m); applyErr != nil {
				return applyErr
			}
			report.AppliedVersions = append(report.AppliedVersions, m.version)
			logger.InfoContext(ctx, "applied website migration",
				slog.Int64("migration_version", m.version),
				slog.String("migration_file", m.name),
			)
		}

		activeKey, keyErr := ensureActiveSchemaDEK(ctx, conn, kek, encCfg.AEADAlgorithm)
		if keyErr != nil {
			return keyErr
		}
		report.ActiveSchemaKey = activeKey
		return nil
	})
	if lockErr != nil {
		return MigrationReport{}, lockErr
	}

	logger.InfoContext(ctx, "verified active website encryption key",
		slog.Uint64("key_version", uint64(report.ActiveSchemaKey.KeyVersion)),
		slog.String("wrap_alg", report.ActiveSchemaKey.WrapAlg),
		slog.String("aead_alg", report.ActiveSchemaKey.AEADAlg.String()),
		slog.String("status", string(report.ActiveSchemaKey.Status)),
	)
	return report, nil
}

func withMigrationAdvisoryLock(
	ctx context.Context,
	pool *pgxpool.Pool,
	logger *slog.Logger,
	fn func(conn *pgxpool.Conn) error,
) error {
	conn, err := pool.Acquire(ctx)
	if err != nil {
		return fmt.Errorf("acquire postgres connection for migration: %w", err)
	}
	defer conn.Release()

	if _, lockErr := conn.Exec(ctx, `SELECT pg_advisory_lock($1)`, migrateAdvisoryLockKey); lockErr != nil {
		return fmt.Errorf("acquire migration advisory lock: %w", lockErr)
	}
	defer func() {
		unlockCtx := context.WithoutCancel(ctx)
		if _, unlockErr := conn.Exec(unlockCtx, `SELECT pg_advisory_unlock($1)`, migrateAdvisoryLockKey); unlockErr != nil {
			logger.WarnContext(unlockCtx, "failed to release migration advisory lock", slog.String("error", unlockErr.Error()))
		}
	}()

	return fn(conn)
}

func prepareMigrationSession(
	ctx context.Context,
	conn DBTX,
	logger *slog.Logger,
) (PostgresBaseline, map[int64]bool, error) {
	baseline, err := VerifyPostgresBaseline(ctx, conn)
	if err != nil {
		return PostgresBaseline{}, nil, err
	}
	logger.InfoContext(ctx, "verified postgresql 19+ baseline",
		slog.Int("server_version_num", baseline.ServerVersionNum),
		slog.String("data_checksums", baseline.DataChecksums),
		slog.String("io_method", baseline.IOMethod),
	)

	if ledgerErr := ensureMigrationLedger(ctx, conn); ledgerErr != nil {
		return PostgresBaseline{}, nil, ledgerErr
	}
	applied, err := loadAppliedMigrations(ctx, conn)
	if err != nil {
		return PostgresBaseline{}, nil, err
	}
	return baseline, applied, nil
}

func applySingleMigration(ctx context.Context, conn txBeginner, m migrationFile) error {
	return withTx(ctx, conn, pgx.ReadCommitted, func(txCtx context.Context, tx pgx.Tx) error {
		if _, err := tx.Exec(txCtx, m.sql); err != nil {
			return fmt.Errorf("apply migration v%d (%s): %w", m.version, m.name, err)
		}
		const recordSQL = `INSERT INTO website.schema_migrations (version) VALUES ($1) ON CONFLICT (version) DO NOTHING`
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
			IF NOT EXISTS (SELECT 1 FROM pg_namespace WHERE nspname = 'website') THEN
				CREATE SCHEMA website;
			END IF;
		END
		$$;

		CREATE TABLE IF NOT EXISTS website.schema_migrations (
			version    BIGINT      PRIMARY KEY,
			applied_at TIMESTAMPTZ NOT NULL DEFAULT now()
		);
	`
	if _, err := db.Exec(ctx, createLedgerSQL); err != nil {
		return fmt.Errorf("ensure website.schema_migrations: %w", mapPGError(err))
	}
	return nil
}

func loadAppliedMigrations(ctx context.Context, db DBTX) (map[int64]bool, error) {
	rows, err := db.Query(ctx, `SELECT version FROM website.schema_migrations ORDER BY version ASC`)
	if err != nil {
		return nil, fmt.Errorf("query website.schema_migrations: %w", mapPGError(err))
	}
	defer rows.Close()

	applied := make(map[int64]bool)
	for rows.Next() {
		var v int64
		if scanErr := rows.Scan(&v); scanErr != nil {
			return nil, fmt.Errorf("scan website.schema_migrations version: %w", scanErr)
		}
		applied[v] = true
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate website.schema_migrations: %w", err)
	}
	return applied, nil
}

func loadEmbeddedMigrations() ([]migrationFile, error) {
	paths, err := fs.Glob(migrationFS, "migrations/*.sql")
	if err != nil {
		return nil, fmt.Errorf("glob embedded migrations directory: %w", err)
	}

	migrations := make([]migrationFile, 0, len(paths))
	seen := make(map[int64]string, len(paths))

	for _, filePath := range paths {
		m, readErr := readEmbeddedMigration(filePath)
		if readErr != nil {
			return nil, readErr
		}
		if prev, dup := seen[m.version]; dup {
			return nil, fmt.Errorf("%w: duplicate migration version %d (%s and %s)", domain.ErrInvalidArgument, m.version, prev, m.name)
		}
		seen[m.version] = m.name
		migrations = append(migrations, m)
	}

	slices.SortFunc(migrations, func(a, b migrationFile) int {
		return cmp.Compare(a.version, b.version)
	})
	return migrations, nil
}

func readEmbeddedMigration(filePath string) (migrationFile, error) {
	name := path.Base(filePath)
	version, err := parseMigrationVersion(name)
	if err != nil {
		return migrationFile{}, err
	}
	rawSQL, err := fs.ReadFile(migrationFS, filePath)
	if err != nil {
		return migrationFile{}, fmt.Errorf("read embedded migration %s: %w", name, err)
	}
	return migrationFile{
		version: version,
		name:    name,
		sql:     string(rawSQL),
	}, nil
}

func parseMigrationVersion(filename string) (int64, error) {
	prefix, _, ok := strings.Cut(filename, "_")
	if !ok {
		return 0, fmt.Errorf("%w: migration file %q missing numeric version prefix", domain.ErrInvalidArgument, filename)
	}
	version, err := strconv.ParseInt(prefix, 10, 64)
	if err != nil || version <= 0 {
		return 0, fmt.Errorf("%w: invalid migration version prefix in %q", domain.ErrInvalidArgument, filename)
	}
	return version, nil
}
