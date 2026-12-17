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

var (
	_ DBTX = (*pgxpool.Pool)(nil)
	_ DBTX = (pgx.Tx)(nil)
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
		poolCfg.ConnConfig.RuntimeParams["application_name"] = "website-service"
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

// withTx executes fn inside a PostgreSQL transaction on pool with isoLevel.
func withTx(ctx context.Context, pool *pgxpool.Pool, isoLevel pgx.TxIsoLevel, fn func(ctx context.Context, tx pgx.Tx) error) (retErr error) {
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
