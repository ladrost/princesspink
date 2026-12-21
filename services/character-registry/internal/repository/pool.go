// SPDX-License-Identifier: BSD-3-Clause

package repository

import (
	"cmp"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	sharedcfg "github.com/ladrost/princesspink/libs/config"
	"github.com/ladrost/princesspink/services/character-registry/internal/domain"
)

const (
	// Isolated PostgreSQL 19+ schema owned exclusively by character-registry.
	schemaName = "character_registry"
)

// DBTX abstracts query execution across [*pgxpool.Pool] and [pgx.Tx] so
// ledger, profile, and outbox operations compose atomically inside a single
// PostgreSQL transaction.
type DBTX interface {
	Exec(ctx context.Context, sql string, arguments ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

type txBeginner interface {
	DBTX
	BeginTx(ctx context.Context, txOptions pgx.TxOptions) (pgx.Tx, error)
}

var (
	_ DBTX       = (*pgxpool.Pool)(nil)
	_ DBTX       = (pgx.Tx)(nil)
	_ txBeginner = (*pgxpool.Pool)(nil)
	_ txBeginner = (*pgxpool.Conn)(nil)
)

// NewPool constructs a hardened PostgreSQL 19+ [*pgxpool.Pool] from typed
// libs/config settings, preserving low MinConns for Eco Modus PgBouncer
// compatibility and configuring Post-Quantum Hybrid TLS 1.3 in cloud
// environments (ADR-0001, ADR-0012, ADR-0018, ADR-0024).
func NewPool(
	ctx context.Context,
	pgCfg sharedcfg.PostgresConfig,
	env sharedcfg.Environment,
	encCfg sharedcfg.EncryptionConfig,
) (*pgxpool.Pool, error) {
	if err := checkPoolContextAndConfig(ctx, pgCfg, env); err != nil {
		return nil, err
	}
	poolCfg, err := createPoolConfig(pgCfg, env, encCfg)
	if err != nil {
		return nil, err
	}
	pool, err := pgxpool.NewWithConfig(ctx, poolCfg)
	if err != nil {
		return nil, fmt.Errorf("create postgres pool: %w", err)
	}
	if pingErr := pingPGPool(ctx, pool, poolCfg.ConnConfig.ConnectTimeout); pingErr != nil {
		pool.Close()
		return nil, pingErr
	}
	return pool, nil
}

func checkPoolContextAndConfig(ctx context.Context, pgCfg sharedcfg.PostgresConfig, env sharedcfg.Environment) error {
	if ctx == nil {
		return fmt.Errorf("%w: context must not be nil", domain.ErrInvalidArgument)
	}
	if err := pgCfg.Validate(); err != nil {
		return fmt.Errorf("validate postgres config: %w", err)
	}
	if err := pgCfg.ValidateForEnvironment(env); err != nil {
		return fmt.Errorf("validate cloud postgres config: %w", err)
	}
	return nil
}

func pingPGPool(ctx context.Context, pool *pgxpool.Pool, timeout time.Duration) error {
	pingCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	if err := pool.Ping(pingCtx); err != nil {
		return fmt.Errorf("ping postgres: %w", err)
	}
	return nil
}

func createPoolConfig(
	pgCfg sharedcfg.PostgresConfig,
	env sharedcfg.Environment,
	encCfg sharedcfg.EncryptionConfig,
) (*pgxpool.Config, error) {
	poolCfg, err := initBasePoolConfig(pgCfg)
	if err != nil {
		return nil, err
	}

	applyPoolLimitsAndRuntime(poolCfg, pgCfg)

	tlsCfg, err := resolvePostgresTLSConfig(pgCfg, env, encCfg, poolCfg.ConnConfig.Host)
	if err != nil {
		return nil, err
	}
	if tlsCfg != nil {
		poolCfg.ConnConfig.TLSConfig = tlsCfg
	}
	return poolCfg, nil
}

func initBasePoolConfig(pgCfg sharedcfg.PostgresConfig) (*pgxpool.Config, error) {
	if dsn := strings.TrimSpace(pgCfg.DSN.Expose()); dsn != "" {
		poolCfg, err := pgxpool.ParseConfig(dsn)
		if err != nil {
			return nil, fmt.Errorf("parse postgres connection configuration: %w", domain.ErrInvalidArgument)
		}
		return poolCfg, nil
	}
	if pgCfg.Port < 1 || pgCfg.Port > 65535 {
		return nil, fmt.Errorf("%w: invalid postgres port %d", domain.ErrInvalidArgument, pgCfg.Port)
	}
	poolCfg, err := pgxpool.ParseConfig("sslmode=disable")
	if err != nil {
		return nil, fmt.Errorf("initialize postgres pool configuration: %w", err)
	}
	cc := poolCfg.ConnConfig
	cc.Host = strings.TrimSpace(pgCfg.Host)
	cc.Port = uint16(pgCfg.Port)
	cc.Database = strings.TrimSpace(pgCfg.Database)
	cc.User = strings.TrimSpace(pgCfg.User)
	cc.Password = pgCfg.Password.Expose()
	return poolCfg, nil
}

func applyPoolLimitsAndRuntime(poolCfg *pgxpool.Config, pgCfg sharedcfg.PostgresConfig) {
	poolCfg.MinConns = pgCfg.MinConns
	poolCfg.MaxConns = pgCfg.MaxConns
	poolCfg.MaxConnLifetime = pgCfg.MaxConnLifetime
	poolCfg.MaxConnIdleTime = pgCfg.MaxConnIdleTime
	poolCfg.HealthCheckPeriod = pgCfg.HealthCheckPeriod
	poolCfg.ConnConfig.ConnectTimeout = pgCfg.ConnectTimeout

	if poolCfg.ConnConfig.RuntimeParams == nil {
		poolCfg.ConnConfig.RuntimeParams = make(map[string]string, 2)
	}
	rp := poolCfg.ConnConfig.RuntimeParams
	rp["search_path"] = cmp.Or(rp["search_path"], schemaName)
	if app := strings.TrimSpace(pgCfg.ApplicationName); app != "" {
		rp["application_name"] = app
	} else {
		rp["application_name"] = cmp.Or(rp["application_name"], "character-registry")
	}
}

func resolvePostgresTLSConfig(
	pgCfg sharedcfg.PostgresConfig,
	env sharedcfg.Environment,
	encCfg sharedcfg.EncryptionConfig,
	host string,
) (*tls.Config, error) {
	mode := strings.ToLower(strings.TrimSpace(pgCfg.SSLMode))
	if !env.IsCloud() && (mode == "" || mode == "disable" || mode == "allow" || mode == "prefer") {
		return nil, nil
	}
	caPath := strings.TrimSpace(pgCfg.SSLRootCertFile)
	tlsOpts := encCfg.ApplyTLSPolicy(sharedcfg.TLSFileOptions{
		MinVersion:         pgCfg.TLSMinVersion,
		CAFile:             caPath,
		ServerName:         strings.TrimSpace(host),
		InsecureSkipVerify: !env.IsCloud() && mode == "require" && caPath == "",
	})
	cfg, err := sharedcfg.BuildClientTLSConfig(env, tlsOpts)
	if err != nil {
		return nil, fmt.Errorf("build postgres PQ TLS 1.3 config: %w", err)
	}
	return cfg, nil
}

func withTx(ctx context.Context, pool txBeginner, isoLevel pgx.TxIsoLevel, fn func(ctx context.Context, tx pgx.Tx) error) error {
	switch {
	case pool == nil:
		return fmt.Errorf("%w: postgres pool is nil", domain.ErrInvalidArgument)
	case fn == nil:
		return fmt.Errorf("%w: transaction callback is nil", domain.ErrInvalidArgument)
	}

	tx, err := pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: isoLevel})
	if err != nil {
		return fmt.Errorf("begin postgres transaction: %w", mapPGError(err))
	}
	if err := fn(ctx, tx); err != nil {
		return rollbackTxError(ctx, tx, mapPGError(err))
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit postgres transaction: %w", mapPGError(err))
	}
	return nil
}

func rollbackTxError(ctx context.Context, tx pgx.Tx, cause error) error {
	if rbErr := tx.Rollback(ctx); rbErr != nil && !errors.Is(rbErr, pgx.ErrTxClosed) {
		return errors.Join(cause, fmt.Errorf("rollback postgres transaction: %w", rbErr))
	}
	return cause
}

func mapPGError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("%w: %w", domain.ErrNotFound, err)
	}

	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) {
		return err
	}

	switch pgErr.Code {
	case "23505", "23P01":
		// unique_violation or exclusion_violation (e.g., overlapping maternal pregnancy)
		return fmt.Errorf("%w: %s", domain.ErrConflict, pgErr.Message)
	case "23503":
		return fmt.Errorf("%w: %s", domain.ErrInvalidArgument, pgErr.Message)
	case "23514":
		return fmt.Errorf("%w: %s", domain.ErrFailedPrecondition, pgErr.Message)
	case "42501":
		return fmt.Errorf("%w: %s", domain.ErrPermissionDenied, pgErr.Message)
	default:
		return err
	}
}
