// SPDX-License-Identifier: BSD-3-Clause

package repository

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"path"
	"sort"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	sharedcfg "github.com/ladrost/princesspink/libs/config"
	"github.com/ladrost/princesspink/libs/uuid"
	"github.com/ladrost/princesspink/services/user-admin/internal/domain"
)

const (
	// MinPostgresVersionNum enforces the PostgreSQL 19+ baseline (ADR-0001).
	MinPostgresVersionNum = 190000

	// Deterministic 64-bit PostgreSQL advisory lock identifier serializing
	// concurrent `user-admin migrate` Jobs safely.
	migrateAdvisoryLockKey int64 = 0x70705f75615f6d67 // "pp_ua_mg"
)

// PostgresBaseline captures verified PostgreSQL 19+ server guardrails inspected
// by [VerifyPostgresBaseline] before executing migrations (ADR-0001, ADR-0017).
type PostgresBaseline struct {
	// ServerVersionNum is PostgreSQL's integer server_version_num (>= 190000).
	ServerVersionNum int

	// DataChecksums is the cluster's data_checksums setting (must be "on").
	DataChecksums string

	// IOMethod is PostgreSQL 19's configured io_method (must not be "io_uring").
	IOMethod string
}

// MigrationReport summarizes an idempotent [Migrate] execution.
type MigrationReport struct {
	// Baseline records the verified PostgreSQL 19+ cluster properties.
	Baseline PostgresBaseline

	// AppliedVersions lists migration version numbers newly applied in this run.
	AppliedVersions []int64

	// ActiveSchemaKey describes the verified ACTIVE entry in user_admin.encryption_keys.
	ActiveSchemaKey SchemaKeyRecord
}

type migrationFile struct {
	version int64
	name    string
	sql     string
}

// VerifyPostgresBaseline enforces ADR-0001 and ADR-0017 PostgreSQL 19+
// pre-flight requirements: server_version_num >= 190000, native SELECT uuidv7(),
// data_checksums = on, and io_method <> 'io_uring'.
func VerifyPostgresBaseline(ctx context.Context, db DBTX) (PostgresBaseline, error) {
	if db == nil {
		return PostgresBaseline{}, fmt.Errorf("%w: database handle is nil", domain.ErrInvalidArgument)
	}

	var (
		versionNum int
		checksums  string
		ioMethod   string
		rawUUID    string
	)
	const preflightSQL = `
		SELECT
			current_setting('server_version_num')::int,
			current_setting('data_checksums'),
			current_setting('io_method'),
			uuidv7()::text
	`
	if err := db.QueryRow(ctx, preflightSQL).Scan(&versionNum, &checksums, &ioMethod, &rawUUID); err != nil {
		return PostgresBaseline{}, fmt.Errorf("postgresql 19+ baseline pre-flight query failed: %w", err)
	}

	if versionNum < MinPostgresVersionNum {
		return PostgresBaseline{}, fmt.Errorf(
			"%w: PostgreSQL 19+ (server_version_num >= %d) is required, got %d (ADR-0001)",
			domain.ErrFailedPrecondition,
			MinPostgresVersionNum,
			versionNum,
		)
	}
	if !strings.EqualFold(strings.TrimSpace(checksums), "on") {
		return PostgresBaseline{}, fmt.Errorf(
			"%w: PostgreSQL data_checksums must be 'on', got %q (ADR-0001, ADR-0017)",
			domain.ErrFailedPrecondition,
			checksums,
		)
	}
	if strings.EqualFold(strings.TrimSpace(ioMethod), "io_uring") {
		return PostgresBaseline{}, fmt.Errorf(
			"%w: PostgreSQL io_method='io_uring' is forbidden (Azure Database for PostgreSQL Flexible Server requires worker I/O; ADR-0001)",
			domain.ErrFailedPrecondition,
		)
	}
	parsedUUID, err := uuid.ParseNonNil(rawUUID)
	if err != nil || !parsedUUID.IsV7() {
		return PostgresBaseline{}, fmt.Errorf(
			"%w: native PostgreSQL uuidv7() returned invalid UUIDv7 %q",
			domain.ErrFailedPrecondition,
			rawUUID,
		)
	}

	return PostgresBaseline{
		ServerVersionNum: versionNum,
		DataChecksums:    checksums,
		IOMethod:         ioMethod,
	}, nil
}

// Migrate executes pre-flight PostgreSQL 19+ verification, applies all pending
// embedded forward-only user_admin.* SQL migrations idempotently under a
// PostgreSQL advisory lock, and initializes user_admin.encryption_keys from
// USER_ADMIN_KEK_FILE (ADR-0001, ADR-0017, ADR-0024, ADR-0025).
func Migrate(
	ctx context.Context,
	pool *pgxpool.Pool,
	encCfg sharedcfg.EncryptionConfig,
	logger *slog.Logger,
) (MigrationReport, error) {
	if pool == nil {
		return MigrationReport{}, fmt.Errorf("%w: postgres pool is nil", domain.ErrInvalidArgument)
	}
	return runMigrate(ctx, func(lockCtx context.Context, l *slog.Logger, fn func(txBeginner) error) error {
		return pool.AcquireFunc(lockCtx, func(conn *pgxpool.Conn) error {
			return withAdvisoryLock(lockCtx, conn, l, fn)
		})
	}, encCfg, logger)
}

func withAdvisoryLock(
	ctx context.Context,
	conn txBeginner,
	logger *slog.Logger,
	fn func(txBeginner) error,
) error {
	if _, lockErr := conn.Exec(ctx, `SELECT pg_advisory_lock($1)`, migrateAdvisoryLockKey); lockErr != nil {
		return fmt.Errorf("acquire migration advisory lock: %w", lockErr)
	}
	defer releaseAdvisoryLock(ctx, conn, logger)
	return fn(conn)
}

func releaseAdvisoryLock(ctx context.Context, db DBTX, logger *slog.Logger) {
	// Use a non-canceled background context for unlocking if ctx expired
	// mid-run; conn.Release() will also clean up on disconnect.
	unlockCtx := context.WithoutCancel(ctx)
	if _, unlockErr := db.Exec(unlockCtx, `SELECT pg_advisory_unlock($1)`, migrateAdvisoryLockKey); unlockErr != nil {
		logger.WarnContext(unlockCtx, "failed to release migration advisory lock", slog.String("error", unlockErr.Error()))
	}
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
	if lockErr := withLock(ctx, logger, func(conn txBeginner) error {
		baseline, err := VerifyPostgresBaseline(ctx, conn)
		if err != nil {
			return err
		}
		logger.InfoContext(ctx, "verified postgresql 19+ baseline",
			slog.Int("server_version_num", baseline.ServerVersionNum),
			slog.String("data_checksums", baseline.DataChecksums),
			slog.String("io_method", baseline.IOMethod),
		)

		if ledgerErr := ensureMigrationLedger(ctx, conn); ledgerErr != nil {
			return ledgerErr
		}

		applied, err := loadAppliedMigrations(ctx, conn)
		if err != nil {
			return err
		}

		var newlyApplied []int64
		for _, m := range migrations {
			if applied[m.version] {
				continue
			}

			tx, txErr := conn.BeginTx(ctx, pgx.TxOptions{})
			if txErr != nil {
				return fmt.Errorf("begin migration v%d (%s): %w", m.version, m.name, txErr)
			}

			if _, execErr := tx.Exec(ctx, m.sql); execErr != nil {
				if rbErr := tx.Rollback(ctx); rbErr != nil && !errors.Is(rbErr, pgx.ErrTxClosed) {
					return errors.Join(
						fmt.Errorf("apply migration v%d (%s): %w", m.version, m.name, execErr),
						fmt.Errorf("rollback migration v%d (%s): %w", m.version, m.name, rbErr),
					)
				}
				return fmt.Errorf("apply migration v%d (%s): %w", m.version, m.name, execErr)
			}

			if _, recErr := tx.Exec(
				ctx,
				`INSERT INTO user_admin.schema_migrations (version) VALUES ($1) ON CONFLICT (version) DO NOTHING`,
				m.version,
			); recErr != nil {
				if rbErr := tx.Rollback(ctx); rbErr != nil && !errors.Is(rbErr, pgx.ErrTxClosed) {
					return errors.Join(
						fmt.Errorf("record migration v%d (%s): %w", m.version, m.name, recErr),
						fmt.Errorf("rollback migration v%d (%s): %w", m.version, m.name, rbErr),
					)
				}
				return fmt.Errorf("record migration v%d (%s): %w", m.version, m.name, recErr)
			}

			if commitErr := tx.Commit(ctx); commitErr != nil {
				return fmt.Errorf("commit migration v%d (%s): %w", m.version, m.name, commitErr)
			}

			newlyApplied = append(newlyApplied, m.version)
			logger.InfoContext(ctx, "applied user_admin migration",
				slog.Int64("migration_version", m.version),
				slog.String("migration_file", m.name),
			)
		}

		activeKey, err := ensureActiveSchemaDEK(ctx, conn, kek, encCfg.AEADAlgorithm)
		if err != nil {
			return err
		}

		logger.InfoContext(ctx, "verified active user_admin encryption key",
			slog.Uint64("key_version", uint64(activeKey.KeyVersion)),
			slog.String("wrap_alg", activeKey.WrapAlg),
			slog.String("aead_alg", activeKey.AEADAlg.String()),
			slog.String("status", string(activeKey.Status)),
		)

		report = MigrationReport{
			Baseline:        baseline,
			AppliedVersions: newlyApplied,
			ActiveSchemaKey: activeKey,
		}
		return nil
	}); lockErr != nil {
		return MigrationReport{}, lockErr
	}
	return report, nil
}

func ensureMigrationLedger(ctx context.Context, db DBTX) error {
	const createLedgerSQL = `
		DO $$
		BEGIN
			IF NOT EXISTS (SELECT 1 FROM pg_namespace WHERE nspname = 'user_admin') THEN
				CREATE SCHEMA user_admin;
			END IF;
		END
		$$;

		CREATE TABLE IF NOT EXISTS user_admin.schema_migrations (
			version    BIGINT      PRIMARY KEY,
			applied_at TIMESTAMPTZ NOT NULL DEFAULT now()
		);
	`
	if _, err := db.Exec(ctx, createLedgerSQL); err != nil {
		return fmt.Errorf("ensure user_admin.schema_migrations: %w", MapPGError(err))
	}
	return nil
}

func loadAppliedMigrations(ctx context.Context, db DBTX) (map[int64]bool, error) {
	rows, err := db.Query(ctx, `SELECT version FROM user_admin.schema_migrations ORDER BY version ASC`)
	if err != nil {
		return nil, fmt.Errorf("query user_admin.schema_migrations: %w", MapPGError(err))
	}
	defer rows.Close()

	applied := make(map[int64]bool)
	for rows.Next() {
		var v int64
		if scanErr := rows.Scan(&v); scanErr != nil {
			return nil, fmt.Errorf("scan user_admin.schema_migrations version: %w", scanErr)
		}
		applied[v] = true
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate user_admin.schema_migrations: %w", err)
	}
	return applied, nil
}

func loadEmbeddedMigrations() ([]migrationFile, error) {
	entries, err := fs.ReadDir(migrationFS, "migrations")
	if err != nil {
		return nil, fmt.Errorf("read embedded migrations directory: %w", err)
	}

	migrations := make([]migrationFile, 0, len(entries))
	seen := make(map[int64]string, len(entries))

	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".sql") {
			continue
		}
		version, parseErr := parseMigrationVersion(entry.Name())
		if parseErr != nil {
			return nil, parseErr
		}
		if prev, dup := seen[version]; dup {
			return nil, fmt.Errorf("%w: duplicate migration version %d (%s and %s)", domain.ErrInvalidArgument, version, prev, entry.Name())
		}
		seen[version] = entry.Name()

		rawSQL, readErr := fs.ReadFile(migrationFS, path.Join("migrations", entry.Name()))
		if readErr != nil {
			return nil, fmt.Errorf("read embedded migration %s: %w", entry.Name(), readErr)
		}
		migrations = append(migrations, migrationFile{
			version: version,
			name:    entry.Name(),
			sql:     string(rawSQL),
		})
	}

	sort.Slice(migrations, func(i, j int) bool {
		return migrations[i].version < migrations[j].version
	})
	return migrations, nil
}

func parseMigrationVersion(filename string) (int64, error) {
	prefix, _, found := strings.Cut(filename, "_")
	if !found || prefix == "" {
		return 0, fmt.Errorf("%w: migration filename %q must start with <version>_", domain.ErrInvalidArgument, filename)
	}
	v, err := strconv.ParseInt(prefix, 10, 64)
	if err != nil || v <= 0 {
		return 0, fmt.Errorf("%w: migration filename %q has invalid numeric version %q", domain.ErrInvalidArgument, filename, prefix)
	}
	return v, nil
}
