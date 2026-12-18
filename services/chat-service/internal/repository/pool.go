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
	"github.com/ladrost/princesspink/services/chat-service/internal/domain"
)

const (
	// Isolated PostgreSQL 19+ schema owned by Bounded Context 3 (`chat.*`).
	schemaName = "chat"
)

// DBTX abstracts query execution across [*pgxpool.Pool], [*pgxpool.Conn], and
// [pgx.Tx] so channel, message, block, moderation, and outbox mutations compose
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
	if err := checkPoolPreconditions(ctx, pgCfg, env); err != nil {
		return nil, err
	}
	poolCfg, err := assemblePoolConfig(pgCfg, env, encCfg)
	if err != nil {
		return nil, err
	}
	return openVerifiedPool(ctx, poolCfg, pgCfg)
}

func checkPoolPreconditions(ctx context.Context, pgCfg sharedcfg.PostgresConfig, env sharedcfg.Environment) error {
	if ctx == nil {
		return fmt.Errorf("%w: context must not be nil", domain.ErrInvalidArgument)
	}
	if err := errors.Join(pgCfg.Validate(), pgCfg.ValidateForEnvironment(env)); err != nil {
		return fmt.Errorf("validate postgres configuration: %w", err)
	}
	return nil
}

func openVerifiedPool(ctx context.Context, poolCfg *pgxpool.Config, pgCfg sharedcfg.PostgresConfig) (*pgxpool.Pool, error) {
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
		return nil, fmt.Errorf("parse postgres connection configuration: %w", domain.ErrInvalidArgument)
	}
	applyPoolSettings(poolCfg, pgCfg)

	tlsCfg, tlsErr := postgresTLSConfig(pgCfg, env, encCfg, poolCfg.ConnConfig.Host)
	if tlsErr != nil {
		return nil, tlsErr
	}
	poolCfg.ConnConfig.TLSConfig = tlsCfg
	return poolCfg, nil
}

func applyPoolSettings(poolCfg *pgxpool.Config, pgCfg sharedcfg.PostgresConfig) {
	poolCfg.MinConns = pgCfg.MinConns
	poolCfg.MaxConns = pgCfg.MaxConns
	poolCfg.MaxConnLifetime = pgCfg.MaxConnLifetime
	poolCfg.MaxConnIdleTime = pgCfg.MaxConnIdleTime
	poolCfg.HealthCheckPeriod = pgCfg.HealthCheckPeriod
	poolCfg.ConnConfig.ConnectTimeout = pgCfg.ConnectTimeout
	applyRuntimeParams(poolCfg.ConnConfig, pgCfg.ApplicationName)
}

func formatPoolConnInput(pgCfg sharedcfg.PostgresConfig) (string, error) {
	if !pgCfg.DSN.IsEmpty() {
		return strings.TrimSpace(pgCfg.DSN.Expose()), nil
	}
	if pgCfg.Port < 1 || pgCfg.Port > 65535 {
		return "", fmt.Errorf("%w: invalid postgres port %d", domain.ErrInvalidArgument, pgCfg.Port)
	}

	tokens := []string{
		formatConnKV("host", strings.TrimSpace(pgCfg.Host)),
		formatConnKV("port", strconv.Itoa(pgCfg.Port)),
		formatConnKV("dbname", strings.TrimSpace(pgCfg.Database)),
		formatConnKV("user", strings.TrimSpace(pgCfg.User)),
	}
	if !pgCfg.Password.IsEmpty() {
		tokens = append(tokens, formatConnKV("password", pgCfg.Password.Expose()))
	}
	tokens = append(tokens, formatConnKV("sslmode", "disable"))
	return strings.Join(tokens, " "), nil
}

var connValueEscaper = strings.NewReplacer(`\`, `\\`, `'`, `\'`)

func formatConnKV(key, val string) string {
	return key + "='" + connValueEscaper.Replace(val) + "'"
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
		params["application_name"] = "chat-service"
	}
}

func postgresTLSConfig(
	pgCfg sharedcfg.PostgresConfig,
	env sharedcfg.Environment,
	encCfg sharedcfg.EncryptionConfig,
	host string,
) (*tls.Config, error) {
	needTLS, skipVerify := resolvePostgresTLSPolicy(env, pgCfg.SSLMode, pgCfg.SSLRootCertFile)
	if !needTLS {
		return nil, nil
	}
	tlsOpts := encCfg.ApplyTLSPolicy(sharedcfg.TLSFileOptions{
		CAFile:             strings.TrimSpace(pgCfg.SSLRootCertFile),
		InsecureSkipVerify: skipVerify,
		MinVersion:         pgCfg.TLSMinVersion,
		ServerName:         strings.TrimSpace(host),
	})
	cfg, err := sharedcfg.BuildClientTLSConfig(env, tlsOpts)
	if err != nil {
		return nil, fmt.Errorf("build postgres PQ TLS 1.3 config: %w", err)
	}
	return cfg, nil
}

func resolvePostgresTLSPolicy(env sharedcfg.Environment, sslMode, rootCertFile string) (bool, bool) {
	mode := strings.ToLower(strings.TrimSpace(sslMode))
	if !env.IsCloud() && (mode == "" || mode == "disable" || mode == "allow" || mode == "prefer") {
		return false, false
	}
	skipVerify := !env.IsCloud() && mode == "require" && strings.TrimSpace(rootCertFile) == ""
	return true, skipVerify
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
	pgErr, ok := errors.AsType[*pgconn.PgError](err)
	if !ok {
		return err
	}
	return translatePGErrorCode(pgErr, err)
}

func translatePGErrorCode(pgErr *pgconn.PgError, fallback error) error {
	if pgErr.Code == "42501" {
		return fmt.Errorf("%w: insufficient database privilege", domain.ErrPermissionDenied)
	}
	if sentinel, mapped := pgCodeSentinels[pgErr.Code]; mapped {
		return fmt.Errorf("%w: %s", sentinel, pgErr.ConstraintName)
	}
	return fallback
}

var pgCodeSentinels = map[string]error{
	"23505": domain.ErrConflict,
	"23514": domain.ErrFailedPrecondition,
	"23503": domain.ErrFailedPrecondition,
}
