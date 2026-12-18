// SPDX-License-Identifier: BSD-3-Clause

package repository

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	sharedcfg "github.com/ladrost/princesspink/libs/config"
	"github.com/ladrost/princesspink/services/chat-world-registry/internal/domain"
)

const (
	// Isolated PostgreSQL 19+ schema owned by Bounded Context 3 (`chat.*`).
	schemaName = "chat"
)

// DBTX abstracts query execution across [*pgxpool.Pool], [*pgxpool.Conn], and
// [pgx.Tx] so World Chat Server, channel, and outbox mutations compose
// atomically inside a single PostgreSQL transaction.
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
	if ctx == nil {
		return nil, fmt.Errorf("%w: context must not be nil", domain.ErrInvalidArgument)
	}
	if err := errors.Join(pgCfg.Validate(), pgCfg.ValidateForEnvironment(env)); err != nil {
		return nil, fmt.Errorf("validate postgres configuration: %w", err)
	}

	poolCfg, err := assemblePoolConfig(pgCfg, env, encCfg)
	if err != nil {
		return nil, err
	}

	pool, err := pgxpool.NewWithConfig(ctx, poolCfg)
	if err != nil {
		return nil, fmt.Errorf("create postgres pool: %w", err)
	}

	pingCtx, cancel := context.WithTimeout(ctx, pgCfg.ConnectTimeout)
	defer cancel()
	if pingErr := pool.Ping(pingCtx); pingErr != nil {
		pool.Close()
		return nil, fmt.Errorf("ping postgres: %w", pingErr)
	}
	return pool, nil
}

func assemblePoolConfig(
	pgCfg sharedcfg.PostgresConfig,
	env sharedcfg.Environment,
	encCfg sharedcfg.EncryptionConfig,
) (*pgxpool.Config, error) {
	connInput, err := formatPoolConnInput(pgCfg)
	if err != nil {
		return nil, err
	}

	poolCfg, err := pgxpool.ParseConfig(connInput)
	if err != nil {
		// Never surface raw DSN or password material in error messages.
		return nil, fmt.Errorf("parse postgres connection configuration: %w", domain.ErrInvalidArgument)
	}

	poolCfg.MinConns = pgCfg.MinConns
	poolCfg.MaxConns = pgCfg.MaxConns
	poolCfg.MaxConnLifetime = pgCfg.MaxConnLifetime
	poolCfg.MaxConnIdleTime = pgCfg.MaxConnIdleTime
	poolCfg.HealthCheckPeriod = pgCfg.HealthCheckPeriod
	poolCfg.ConnConfig.ConnectTimeout = pgCfg.ConnectTimeout
	applyRuntimeParams(poolCfg.ConnConfig, pgCfg.ApplicationName)

	tlsCfg, tlsErr := postgresTLSConfig(pgCfg, env, encCfg, poolCfg.ConnConfig.Host)
	if tlsErr != nil {
		return nil, tlsErr
	}
	if tlsCfg != nil {
		poolCfg.ConnConfig.TLSConfig = tlsCfg
	}
	return poolCfg, nil
}

func formatPoolConnInput(pgCfg sharedcfg.PostgresConfig) (string, error) {
	if !pgCfg.DSN.IsEmpty() {
		return strings.TrimSpace(pgCfg.DSN.Expose()), nil
	}
	if pgCfg.Port < 1 || pgCfg.Port > 65535 {
		return "", fmt.Errorf("%w: invalid postgres port %d", domain.ErrInvalidArgument, pgCfg.Port)
	}

	// Build an explicit libpq keyword string so pgx ignores ambient PG* env vars.
	var sb strings.Builder
	writeKV := func(k, v string) {
		if sb.Len() > 0 {
			sb.WriteByte(' ')
		}
		esc := strings.NewReplacer(`\`, `\\`, `'`, `\'`).Replace(v)
		sb.WriteString(k)
		sb.WriteString("='")
		sb.WriteString(esc)
		sb.WriteByte('\'')
	}
	writeKV("host", strings.TrimSpace(pgCfg.Host))
	writeKV("port", strconv.Itoa(pgCfg.Port))
	writeKV("dbname", strings.TrimSpace(pgCfg.Database))
	writeKV("user", strings.TrimSpace(pgCfg.User))
	if !pgCfg.Password.IsEmpty() {
		writeKV("password", pgCfg.Password.Expose())
	}
	writeKV("sslmode", "disable")
	return sb.String(), nil
}

func applyRuntimeParams(connCfg *pgx.ConnConfig, appName string) {
	if connCfg.RuntimeParams == nil {
		connCfg.RuntimeParams = make(map[string]string, 2)
	}
	params := connCfg.RuntimeParams
	if _, ok := params["search_path"]; !ok {
		params["search_path"] = schemaName
	}
	if trimmed := strings.TrimSpace(appName); trimmed != "" {
		params["application_name"] = trimmed
	} else if params["application_name"] == "" {
		params["application_name"] = "chat-world-registry"
	}
}

func postgresTLSConfig(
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
	cfg, err := sharedcfg.BuildClientTLSConfig(env, encCfg.ApplyTLSPolicy(sharedcfg.TLSFileOptions{
		CAFile:             caPath,
		InsecureSkipVerify: !env.IsCloud() && mode == "require" && caPath == "",
		MinVersion:         pgCfg.TLSMinVersion,
		ServerName:         strings.TrimSpace(host),
	}))
	if err != nil {
		return nil, fmt.Errorf("build postgres PQ TLS 1.3 config: %w", err)
	}
	return cfg, nil
}

func withTx(ctx context.Context, pool txBeginner, isoLevel pgx.TxIsoLevel, fn func(ctx context.Context, tx pgx.Tx) error) error {
	if pool == nil {
		return fmt.Errorf("%w: postgres pool is nil", domain.ErrInvalidArgument)
	}
	if fn == nil {
		return fmt.Errorf("%w: transaction callback is nil", domain.ErrInvalidArgument)
	}
	err := pgx.BeginTxFunc(ctx, pool, pgx.TxOptions{IsoLevel: isoLevel}, func(tx pgx.Tx) error {
		return fn(ctx, tx)
	})
	return mapPGError(err)
}

// mapPGError translates PostgreSQL SQLSTATE errors and chat.* constraint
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

	switch pgErr.Code {
	case "23505":
		return fmt.Errorf("%w: %s", domain.ErrConflict, pgErr.ConstraintName)
	case "23514", "23503":
		return fmt.Errorf("%w: %s", domain.ErrFailedPrecondition, pgErr.ConstraintName)
	case "42501":
		return fmt.Errorf("%w: insufficient database privilege", domain.ErrPermissionDenied)
	default:
		return err
	}
}
