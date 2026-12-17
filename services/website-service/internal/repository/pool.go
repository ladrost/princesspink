// SPDX-License-Identifier: BSD-3-Clause

package repository

import (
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
	"github.com/ladrost/princesspink/services/website-service/internal/domain"
)

const (
	// Isolated PostgreSQL 19+ schema owned exclusively by website-service.
	schemaName = "website"
)

// DBTX abstracts query execution across [*pgxpool.Pool] and [pgx.Tx] so
// page, snapshot, and outbox operations compose atomically inside a single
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
	if err := validatePoolInputs(ctx, pgCfg, env); err != nil {
		return nil, err
	}

	poolCfg, err := buildPoolConfig(pgCfg, env, encCfg)
	if err != nil {
		return nil, err
	}

	pool, err := pgxpool.NewWithConfig(ctx, poolCfg)
	if err != nil {
		return nil, fmt.Errorf("create postgres pool: %w", err)
	}

	if pingErr := verifyPoolReady(ctx, pool, pgCfg.ConnectTimeout); pingErr != nil {
		pool.Close()
		return nil, pingErr
	}
	return pool, nil
}

func validatePoolInputs(ctx context.Context, pgCfg sharedcfg.PostgresConfig, env sharedcfg.Environment) error {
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

func buildPoolConfig(
	pgCfg sharedcfg.PostgresConfig,
	env sharedcfg.Environment,
	encCfg sharedcfg.EncryptionConfig,
) (*pgxpool.Config, error) {
	poolCfg, err := parseBasePoolConfig(pgCfg)
	if err != nil {
		return nil, err
	}

	configurePoolTuning(poolCfg, pgCfg)

	tlsCfg, tlsErr := configurePostgresTLS(pgCfg, env, encCfg, poolCfg.ConnConfig.Host)
	if tlsErr != nil {
		return nil, tlsErr
	}
	if tlsCfg != nil {
		poolCfg.ConnConfig.TLSConfig = tlsCfg
	}
	return poolCfg, nil
}

func parseBasePoolConfig(pgCfg sharedcfg.PostgresConfig) (*pgxpool.Config, error) {
	if !pgCfg.DSN.IsEmpty() {
		poolCfg, err := pgxpool.ParseConfig(strings.TrimSpace(pgCfg.DSN.Expose()))
		if err != nil {
			// Never include raw DSN or password in returned errors.
			return nil, fmt.Errorf("parse postgres connection configuration: %w", domain.ErrInvalidArgument)
		}
		return poolCfg, nil
	}
	if pgCfg.Port < 1 || pgCfg.Port > 65535 {
		return nil, fmt.Errorf("%w: invalid postgres port %d", domain.ErrInvalidArgument, pgCfg.Port)
	}

	// Provide explicit baseline defaults so pgx never absorbs ambient PG* env vars.
	poolCfg, err := pgxpool.ParseConfig("host=127.0.0.1 port=5432 dbname=postgres user=postgres sslmode=disable")
	if err != nil {
		return nil, fmt.Errorf("initialize postgres pool configuration: %w", err)
	}
	poolCfg.ConnConfig.Host = strings.TrimSpace(pgCfg.Host)
	poolCfg.ConnConfig.Port = uint16(pgCfg.Port)
	poolCfg.ConnConfig.Database = strings.TrimSpace(pgCfg.Database)
	poolCfg.ConnConfig.User = strings.TrimSpace(pgCfg.User)
	poolCfg.ConnConfig.Password = pgCfg.Password.Expose()
	return poolCfg, nil
}

func configurePoolTuning(poolCfg *pgxpool.Config, pgCfg sharedcfg.PostgresConfig) {
	poolCfg.MinConns = pgCfg.MinConns
	poolCfg.MaxConns = pgCfg.MaxConns
	poolCfg.MaxConnLifetime = pgCfg.MaxConnLifetime
	poolCfg.MaxConnIdleTime = pgCfg.MaxConnIdleTime
	poolCfg.HealthCheckPeriod = pgCfg.HealthCheckPeriod
	poolCfg.ConnConfig.ConnectTimeout = pgCfg.ConnectTimeout

	if poolCfg.ConnConfig.RuntimeParams == nil {
		poolCfg.ConnConfig.RuntimeParams = make(map[string]string, 2)
	}
	params := poolCfg.ConnConfig.RuntimeParams
	if _, ok := params["search_path"]; !ok {
		params["search_path"] = schemaName
	}
	switch app := strings.TrimSpace(pgCfg.ApplicationName); {
	case app != "":
		params["application_name"] = app
	case params["application_name"] == "":
		params["application_name"] = "website-service"
	}
}

func configurePostgresTLS(
	pgCfg sharedcfg.PostgresConfig,
	env sharedcfg.Environment,
	encCfg sharedcfg.EncryptionConfig,
	host string,
) (*tls.Config, error) {
	sslMode := strings.ToLower(strings.TrimSpace(pgCfg.SSLMode))
	if !env.IsCloud() {
		switch sslMode {
		case "", "disable", "allow", "prefer":
			return nil, nil
		}
	}

	caFile := strings.TrimSpace(pgCfg.SSLRootCertFile)
	opts := encCfg.ApplyTLSPolicy(sharedcfg.TLSFileOptions{
		MinVersion:         pgCfg.TLSMinVersion,
		CAFile:             caFile,
		ServerName:         strings.TrimSpace(host),
		InsecureSkipVerify: !env.IsCloud() && sslMode == "require" && caFile == "",
	})
	tlsCfg, err := sharedcfg.BuildClientTLSConfig(env, opts)
	if err != nil {
		return nil, fmt.Errorf("build postgres PQ TLS 1.3 config: %w", err)
	}
	return tlsCfg, nil
}

func verifyPoolReady(ctx context.Context, pool *pgxpool.Pool, timeout time.Duration) error {
	pingCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	if err := pool.Ping(pingCtx); err != nil {
		return fmt.Errorf("ping postgres: %w", err)
	}
	return nil
}

// withTx executes fn inside a PostgreSQL transaction on pool with isoLevel.
func withTx(ctx context.Context, pool txBeginner, isoLevel pgx.TxIsoLevel, fn func(ctx context.Context, tx pgx.Tx) error) (retErr error) {
	if pool == nil {
		return fmt.Errorf("%w: postgres pool is nil", domain.ErrInvalidArgument)
	}
	if fn == nil {
		return fmt.Errorf("%w: transaction callback is nil", domain.ErrInvalidArgument)
	}

	tx, err := pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: isoLevel})
	if err != nil {
		return fmt.Errorf("begin postgres transaction: %w", mapPGError(err))
	}

	defer func() {
		if rbErr := tx.Rollback(ctx); rbErr != nil && !errors.Is(rbErr, pgx.ErrTxClosed) && retErr == nil {
			retErr = fmt.Errorf("rollback postgres transaction: %w", rbErr)
		}
	}()

	if err := fn(ctx, tx); err != nil {
		return mapPGError(err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit postgres transaction: %w", mapPGError(err))
	}
	return nil
}

// mapPGError translates PostgreSQL SQLSTATE errors and website.* trigger
// violations into domain sentinel errors without leaking raw SQL details.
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

	msg := strings.ToLower(pgErr.Message)
	switch pgErr.Code {
	case "23505":
		return fmt.Errorf("%w: %s", domain.ErrConflict, pgErr.ConstraintName)
	case "23514":
		switch {
		case strings.Contains(msg, "protected system page") ||
			strings.Contains(msg, "public system page") ||
			strings.Contains(msg, "public page") ||
			strings.Contains(pgErr.ConstraintName, "type_slug_lock") ||
			strings.Contains(pgErr.ConstraintName, "non_system_never_public"):
			return fmt.Errorf("%w: %s", domain.ErrProtectedSystemPage, pgErr.Message)
		case strings.Contains(msg, "published revision") && strings.Contains(msg, "immutable"):
			return fmt.Errorf("%w: %s", domain.ErrImmutableRevision, pgErr.Message)
		default:
			return fmt.Errorf("%w: %s", domain.ErrFailedPrecondition, pgErr.Message)
		}
	case "23503":
		return fmt.Errorf("%w: %s", domain.ErrFailedPrecondition, pgErr.ConstraintName)
	case "42501":
		return fmt.Errorf("%w: insufficient database privilege", domain.ErrPermissionDenied)
	default:
		return err
	}
}
