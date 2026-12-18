// SPDX-License-Identifier: BSD-3-Clause

package repository

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	sharedcfg "github.com/ladrost/princesspink/libs/config"
	"github.com/ladrost/princesspink/libs/uuid"
	"github.com/ladrost/princesspink/services/chat-service/internal/domain"
)

const minPostgresVersionNum = 190000

// PostgresBaseline captures verified PostgreSQL 19+ server guardrails inspected
// by [VerifyPostgresBaseline] (ADR-0001, ADR-0017).
type PostgresBaseline struct {
	DataChecksums    string
	IOMethod         string
	ServerVersionNum int
}

// ReadinessReport summarizes verified PostgreSQL 19+ baseline, schema
// migrations, accessible chat.* tables, and unwrapped ACTIVE DEK readiness for
// `chat-service migrate`.
type ReadinessReport struct {
	Baseline        PostgresBaseline
	ActiveSchemaKey SchemaKeyRecord
	SchemaVersion   int64
}

type pgServerSettings struct {
	checksums  string
	ioMethod   string
	sampleUUID string
	versionNum int
}

func (s pgServerSettings) verify() (PostgresBaseline, error) {
	if err := errors.Join(
		s.checkVersion(),
		s.checkChecksums(),
		s.checkIOMethod(),
		s.checkUUIDv7(),
	); err != nil {
		return PostgresBaseline{}, err
	}
	return PostgresBaseline{
		DataChecksums:    s.checksums,
		IOMethod:         s.ioMethod,
		ServerVersionNum: s.versionNum,
	}, nil
}

func (s pgServerSettings) checkVersion() error {
	if s.versionNum < minPostgresVersionNum {
		return fmt.Errorf("%w: PostgreSQL 19+ (server_version_num >= %d) is required, got %d (ADR-0001)",
			domain.ErrFailedPrecondition, minPostgresVersionNum, s.versionNum)
	}
	return nil
}

func (s pgServerSettings) checkChecksums() error {
	if !strings.EqualFold(strings.TrimSpace(s.checksums), "on") {
		return fmt.Errorf("%w: PostgreSQL data_checksums must be 'on', got %q (ADR-0001, ADR-0017)",
			domain.ErrFailedPrecondition, s.checksums)
	}
	return nil
}

func (s pgServerSettings) checkIOMethod() error {
	if strings.EqualFold(strings.TrimSpace(s.ioMethod), "io_uring") {
		return fmt.Errorf("%w: PostgreSQL io_method='io_uring' is forbidden (Azure Database for PostgreSQL Flexible Server requires worker I/O; ADR-0001)",
			domain.ErrFailedPrecondition)
	}
	return nil
}

func (s pgServerSettings) checkUUIDv7() error {
	uid, err := uuid.ParseNonNil(s.sampleUUID)
	if err != nil || !uid.IsV7() {
		return fmt.Errorf("%w: native PostgreSQL uuidv7() returned invalid UUIDv7 %q",
			domain.ErrFailedPrecondition, s.sampleUUID)
	}
	return nil
}

// VerifyPostgresBaseline enforces ADR-0001 and ADR-0017 PostgreSQL 19+
// pre-flight requirements: server_version_num >= 190000, native SELECT uuidv7(),
// data_checksums = on, and io_method <> 'io_uring'.
func VerifyPostgresBaseline(ctx context.Context, db DBTX) (PostgresBaseline, error) {
	if db == nil {
		return PostgresBaseline{}, fmt.Errorf("%w: database handle is nil", domain.ErrInvalidArgument)
	}

	const settingsSQL = `
		SELECT
			current_setting('server_version_num')::int,
			current_setting('data_checksums'),
			current_setting('io_method'),
			uuidv7()::text
	`
	var settings pgServerSettings
	if err := db.QueryRow(ctx, settingsSQL).Scan(&settings.versionNum, &settings.checksums, &settings.ioMethod, &settings.sampleUUID); err != nil {
		return PostgresBaseline{}, fmt.Errorf("postgresql 19+ baseline pre-flight query failed: %w", err)
	}
	return settings.verify()
}

// VerifyReadiness confirms PostgreSQL 19+ baseline guardrails, verifies that
// chat-world-registry's chat_migrator DDL migrations have applied at least
// v1, checks chat_service_app privileges across all required chat.* tables, and
// unwraps the ACTIVE chat.encryption_keys DEK using CHAT_KEK_FILE.
func VerifyReadiness(
	ctx context.Context,
	pool *pgxpool.Pool,
	encCfg sharedcfg.EncryptionConfig,
	logger *slog.Logger,
) (ReadinessReport, error) {
	if pool == nil {
		return ReadinessReport{}, fmt.Errorf("%w: postgres pool is nil", domain.ErrInvalidArgument)
	}
	return verifyReadinessDB(ctx, pool, encCfg, logger)
}

func verifyReadinessDB(
	ctx context.Context,
	db DBTX,
	encCfg sharedcfg.EncryptionConfig,
	logger *slog.Logger,
) (ReadinessReport, error) {
	if db == nil {
		return ReadinessReport{}, fmt.Errorf("%w: database handle is nil", domain.ErrInvalidArgument)
	}
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}

	baseline, err := VerifyPostgresBaseline(ctx, db)
	if err != nil {
		return ReadinessReport{}, err
	}

	var schemaVer int64
	if verErr := db.QueryRow(ctx, `SELECT COALESCE(MAX(version), 0) FROM chat.schema_migrations`).Scan(&schemaVer); verErr != nil {
		return ReadinessReport{}, fmt.Errorf("query chat.schema_migrations: %w", mapPGError(verErr))
	}
	if schemaVer < 1 {
		return ReadinessReport{}, fmt.Errorf("%w: chat.* schema has not been migrated (run chat-world-registry migrate first)", domain.ErrFailedPrecondition)
	}

	const requiredTablesSQL = `
		SELECT COUNT(*)::int
		FROM information_schema.tables
		WHERE table_schema = 'chat'
			AND table_name = ANY($1)
	`
	required := []string{
		"schema_migrations",
		"encryption_keys",
		"world_servers",
		"user_world_preferences",
		"channels",
		"messages",
		"channel_read_markers",
		"user_blocks",
		"moderation_logs",
		"outbox_events",
	}
	var tableCount int
	if tblErr := db.QueryRow(ctx, requiredTablesSQL, required).Scan(&tableCount); tblErr != nil {
		return ReadinessReport{}, fmt.Errorf("verify chat.* tables: %w", mapPGError(tblErr))
	}
	if tableCount != len(required) {
		return ReadinessReport{}, fmt.Errorf("%w: expected %d chat.* tables, found %d", domain.ErrFailedPrecondition, len(required), tableCount)
	}

	kek, err := DeriveKEK(encCfg)
	if err != nil {
		return ReadinessReport{}, err
	}
	activeRow, found, err := loadActiveKeyRow(ctx, db)
	if err != nil {
		return ReadinessReport{}, err
	}
	if !found {
		return ReadinessReport{}, fmt.Errorf("%w: no ACTIVE key present in chat.encryption_keys", domain.ErrFailedPrecondition)
	}
	ring, err := LoadKeyRing(ctx, db, kek)
	if err != nil {
		return ReadinessReport{}, err
	}
	ring.Zeroize()

	logger.InfoContext(ctx, "verified chat-service schema and encryption readiness",
		slog.Int64("schema_version", schemaVer),
		slog.Uint64("active_key_version", uint64(activeRow.keyVersion)),
		slog.String("aead_alg", activeRow.record.AEADAlg.String()),
	)
	return ReadinessReport{
		Baseline:        baseline,
		ActiveSchemaKey: activeRow.record,
		SchemaVersion:   schemaVer,
	}, nil
}

func verifySchemaWithConn(
	ctx context.Context,
	conn pgx.Tx,
	encCfg sharedcfg.EncryptionConfig,
	logger *slog.Logger,
) (ReadinessReport, error) {
	return verifyReadinessDB(ctx, conn, encCfg, logger)
}
