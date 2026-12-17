// SPDX-License-Identifier: BSD-3-Clause

package repository

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	sharedcfg "github.com/ladrost/princesspink/libs/config"
	"github.com/ladrost/princesspink/services/user-admin/internal/domain"
)

const (
	// Isolated PostgreSQL 19+ schema owned exclusively by user-admin.
	schemaName = "user_admin"
)

// DBTX abstracts query execution across [*pgxpool.Pool] and [pgx.Tx] so
// repository, audit, and outbox operations compose atomically inside a single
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

// PoolTransactor adapts [*pgxpool.Pool] to transactional execution with
// Eco Modus low-MinConns pool discipline and clean rollback error handling.
type PoolTransactor struct {
	pool txBeginner
}

// NewPoolTransactor constructs a [PoolTransactor] wrapping pool.
func NewPoolTransactor(pool *pgxpool.Pool) *PoolTransactor {
	return newPoolTransactor(pool)
}

func newPoolTransactor(pool txBeginner) *PoolTransactor {
	return &PoolTransactor{pool: pool}
}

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
	if err := pgCfg.Validate(); err != nil {
		return nil, fmt.Errorf("validate postgres config: %w", err)
	}
	if err := pgCfg.ValidateForEnvironment(env); err != nil {
		return nil, fmt.Errorf("validate cloud postgres config: %w", err)
	}

	connString := buildConnString(pgCfg)
	poolCfg, err := pgxpool.ParseConfig(connString)
	if err != nil {
		// Never include the raw DSN or password in returned errors.
		return nil, fmt.Errorf("parse postgres connection configuration: %w", domain.ErrInvalidArgument)
	}

	poolCfg.MinConns = pgCfg.MinConns
	poolCfg.MaxConns = pgCfg.MaxConns
	poolCfg.MaxConnLifetime = pgCfg.MaxConnLifetime
	poolCfg.MaxConnIdleTime = pgCfg.MaxConnIdleTime
	poolCfg.HealthCheckPeriod = pgCfg.HealthCheckPeriod
	poolCfg.ConnConfig.ConnectTimeout = pgCfg.ConnectTimeout

	if poolCfg.ConnConfig.RuntimeParams == nil {
		poolCfg.ConnConfig.RuntimeParams = make(map[string]string, 2)
	}
	if _, hasSearchPath := poolCfg.ConnConfig.RuntimeParams["search_path"]; !hasSearchPath {
		poolCfg.ConnConfig.RuntimeParams["search_path"] = schemaName
	}
	if appName := strings.TrimSpace(pgCfg.ApplicationName); appName != "" {
		poolCfg.ConnConfig.RuntimeParams["application_name"] = appName
	} else if _, hasApp := poolCfg.ConnConfig.RuntimeParams["application_name"]; !hasApp {
		poolCfg.ConnConfig.RuntimeParams["application_name"] = "user-admin"
	}

	if tlsCfg, tlsErr := buildPostgresTLSConfig(pgCfg, env, encCfg, poolCfg.ConnConfig.Host); tlsErr != nil {
		return nil, tlsErr
	} else if tlsCfg != nil {
		poolCfg.ConnConfig.TLSConfig = tlsCfg
	}

	pool, err := pgxpool.NewWithConfig(ctx, poolCfg)
	if err != nil {
		return nil, fmt.Errorf("create postgres pool: %w", err)
	}

	pingCtx, cancel := context.WithTimeout(ctx, pgCfg.ConnectTimeout)
	defer cancel()
	if err := pool.Ping(pingCtx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("ping postgres: %w", err)
	}

	return pool, nil
}

func buildConnString(pgCfg sharedcfg.PostgresConfig) string {
	if !pgCfg.DSN.IsEmpty() {
		return strings.TrimSpace(pgCfg.DSN.Expose())
	}

	u := &url.URL{
		Scheme: "postgres",
		Host:   net.JoinHostPort(strings.TrimSpace(pgCfg.Host), strconv.Itoa(pgCfg.Port)),
		Path:   "/" + strings.TrimSpace(pgCfg.Database),
	}
	user := strings.TrimSpace(pgCfg.User)
	if user != "" {
		if !pgCfg.Password.IsEmpty() {
			u.User = url.UserPassword(user, pgCfg.Password.Expose())
		} else {
			u.User = url.User(user)
		}
	}

	q := url.Values{}
	if sslMode := strings.TrimSpace(pgCfg.SSLMode); sslMode != "" {
		q.Set("sslmode", sslMode)
	}
	if rootCert := strings.TrimSpace(pgCfg.SSLRootCertFile); rootCert != "" {
		q.Set("sslrootcert", rootCert)
	}
	u.RawQuery = q.Encode()
	return u.String()
}

func buildPostgresTLSConfig(
	pgCfg sharedcfg.PostgresConfig,
	env sharedcfg.Environment,
	encCfg sharedcfg.EncryptionConfig,
	host string,
) (*tls.Config, error) {
	sslMode := strings.ToLower(strings.TrimSpace(pgCfg.SSLMode))
	if !env.IsCloud() && (sslMode == "disable" || sslMode == "allow" || sslMode == "prefer" || sslMode == "") {
		return nil, nil
	}

	opts := encCfg.ApplyTLSPolicy(sharedcfg.TLSFileOptions{
		MinVersion: pgCfg.TLSMinVersion,
		CAFile:     pgCfg.SSLRootCertFile,
		ServerName: strings.TrimSpace(host),
	})
	if !env.IsCloud() && sslMode == "require" && strings.TrimSpace(pgCfg.SSLRootCertFile) == "" {
		opts.InsecureSkipVerify = true
	}

	tlsCfg, err := sharedcfg.BuildClientTLSConfig(env, opts)
	if err != nil {
		return nil, fmt.Errorf("build postgres PQ TLS 1.3 config: %w", err)
	}
	return tlsCfg, nil
}

// WithTx executes fn inside a PostgreSQL transaction using the requested
// isolation level, rolling back cleanly on error or panic.
func (t *PoolTransactor) WithTx(ctx context.Context, isoLevel pgx.TxIsoLevel, fn func(ctx context.Context, tx pgx.Tx) error) error {
	if t == nil || t.pool == nil {
		return fmt.Errorf("%w: postgres pool is not initialized", domain.ErrFailedPrecondition)
	}
	return withTx(ctx, t.pool, isoLevel, fn)
}

// WithTx executes fn inside a PostgreSQL transaction on pool with the
// specified isolation level and guarantees clean rollback on error.
func WithTx(ctx context.Context, pool *pgxpool.Pool, isoLevel pgx.TxIsoLevel, fn func(ctx context.Context, tx pgx.Tx) error) error {
	if pool == nil {
		return fmt.Errorf("%w: postgres pool is nil", domain.ErrInvalidArgument)
	}
	return withTx(ctx, pool, isoLevel, fn)
}

func withTx(ctx context.Context, pool txBeginner, isoLevel pgx.TxIsoLevel, fn func(ctx context.Context, tx pgx.Tx) error) (retErr error) {
	if pool == nil {
		return fmt.Errorf("%w: postgres pool is nil", domain.ErrInvalidArgument)
	}
	if fn == nil {
		return fmt.Errorf("%w: transaction callback is nil", domain.ErrInvalidArgument)
	}

	tx, err := pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: isoLevel})
	if err != nil {
		return fmt.Errorf("begin postgres transaction: %w", err)
	}

	defer func() {
		if rollbackErr := tx.Rollback(ctx); rollbackErr != nil && !errors.Is(rollbackErr, pgx.ErrTxClosed) {
			if retErr == nil {
				retErr = fmt.Errorf("rollback postgres transaction: %w", rollbackErr)
			}
		}
	}()

	if err := fn(ctx, tx); err != nil {
		return MapPGError(err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit postgres transaction: %w", MapPGError(err))
	}
	return nil
}

// MapPGError translates PostgreSQL SQLSTATE errors and user_admin trigger
// violations into domain sentinel errors without leaking raw SQL statements.
func MapPGError(err error) error {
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
	case "23505": // unique_violation
		return fmt.Errorf("%w: %s", domain.ErrConflict, pgErr.ConstraintName)
	case "40001": // serialization_failure (concurrent SERIALIZABLE race)
		return fmt.Errorf("%w: serialization conflict", domain.ErrConflict)
	case "23514": // check_violation (including domain seal triggers)
		msg := strings.ToLower(pgErr.Message)
		switch {
		case strings.Contains(msg, "system_admin"):
			return fmt.Errorf("%w: %s", domain.ErrSystemAdminRoleImmutable, pgErr.Message)
		case strings.Contains(msg, "deleted"):
			return fmt.Errorf("%w: %s", domain.ErrUserDeletedImmutable, pgErr.Message)
		case strings.Contains(msg, "shredded"):
			return fmt.Errorf("%w: %s", domain.ErrUserKeyShredded, pgErr.Message)
		case strings.Contains(msg, "system_state"):
			return fmt.Errorf("%w: %s", domain.ErrBootstrapAlreadySealed, pgErr.Message)
		default:
			return fmt.Errorf("%w: %s", domain.ErrInvalidArgument, pgErr.ConstraintName)
		}
	case "23503": // foreign_key_violation
		return fmt.Errorf("%w: %s", domain.ErrFailedPrecondition, pgErr.ConstraintName)
	case "42501": // insufficient_privilege
		return fmt.Errorf("%w: database privilege denied", domain.ErrPermissionDenied)
	default:
		return err
	}
}
