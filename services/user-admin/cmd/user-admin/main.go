// SPDX-License-Identifier: BSD-3-Clause

// Command user-admin runs PrincessPink's Identity, Auth, 4-Role RBAC, Group
// Governance, Eco Modus Policy, and European GDPR Data-Subject Rights
// microservice (ADR-0010, ADR-0015, ADR-0017, ADR-0018, ADR-0024, ADR-0025).
//
// Subcommands:
//
//   - serve: starts the internal Post-Quantum Hybrid mTLS gRPC server,
//     internal /healthz /readyz /metrics admin server, and transactional
//     outbox relay publishing decrypted events to NATS JetStream.
//   - migrate: verifies PostgreSQL 19+ baseline requirements, applies embedded
//     forward-only user_admin.* SQL migrations idempotently, and initializes
//     user_admin.encryption_keys from USER_ADMIN_KEK_FILE.
//   - version: prints embedded semantic build metadata.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	sharedcfg "github.com/ladrost/princesspink/libs/config"
	"github.com/ladrost/princesspink/libs/logging"
	"github.com/ladrost/princesspink/libs/telemetry"
	svccfg "github.com/ladrost/princesspink/services/user-admin/internal/config"
	"github.com/ladrost/princesspink/services/user-admin/internal/outbox"
	"github.com/ladrost/princesspink/services/user-admin/internal/repository"
	"github.com/ladrost/princesspink/services/user-admin/internal/service"
	"github.com/ladrost/princesspink/services/user-admin/internal/transport"
)

// Link-time build metadata injected by root Makefile (-ldflags).
var (
	Version   = "0.1.0-dev"
	Commit    = "unknown"
	BuildDate = "unknown"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()

	if err := run(ctx, os.Args[1:], os.Stdout); err != nil {
		if _, writeErr := fmt.Fprintf(os.Stderr, "user-admin: %v\n", err); writeErr != nil {
			os.Exit(1)
		}
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, stdout io.Writer) error {
	subcmd := "serve"
	if len(args) > 0 {
		subcmd = args[0]
	}

	buildInfo := sharedcfg.NewBuildInfo(Version, Commit, BuildDate)

	switch subcmd {
	case "version", "--version", "-v":
		_, err := fmt.Fprintf(stdout, "user-admin version=%s commit=%s build_date=%s\n",
			buildInfo.Version, buildInfo.Commit, buildInfo.BuildDate)
		return err
	case "migrate":
		return runMigrate(ctx, buildInfo)
	case "serve":
		return runServe(ctx, buildInfo)
	default:
		return fmt.Errorf("unknown subcommand %q (expected one of: serve, migrate, version)", subcmd)
	}
}

func runMigrate(ctx context.Context, buildInfo sharedcfg.BuildInfo) error {
	cfg, err := svccfg.LoadMigrate(ctx)
	if err != nil {
		return fmt.Errorf("load migrate configuration: %w", err)
	}

	logger, _, err := logging.New(logging.Config{
		Log:     cfg.Log,
		Service: cfg.Service,
		Build:   buildInfo,
	})
	if err != nil {
		return fmt.Errorf("initialize logger: %w", err)
	}

	pool, err := repository.NewPool(ctx, cfg.Postgres, cfg.Service.Environment, cfg.Encryption)
	if err != nil {
		return fmt.Errorf("connect postgresql 19+: %w", err)
	}
	defer pool.Close()

	report, err := repository.Migrate(ctx, pool, cfg.Encryption, logger)
	if err != nil {
		return fmt.Errorf("migrate user_admin schema: %w", err)
	}

	logger.InfoContext(ctx, "user-admin migration completed",
		slog.Int("newly_applied_count", len(report.AppliedVersions)),
		slog.Uint64("active_key_version", uint64(report.ActiveSchemaKey.KeyVersion)),
		slog.Int("server_version_num", report.Baseline.ServerVersionNum),
	)
	return nil
}

func runServe(ctx context.Context, buildInfo sharedcfg.BuildInfo) error {
	cfg, err := svccfg.Load(ctx)
	if err != nil {
		return fmt.Errorf("load service configuration: %w", err)
	}

	logger, _, err := logging.New(logging.Config{
		Log:     cfg.Log,
		Service: cfg.Service,
		Build:   buildInfo,
	})
	if err != nil {
		return fmt.Errorf("initialize logger: %w", err)
	}

	rt, err := telemetry.Init(
		ctx,
		telemetry.Config{
			Service:   cfg.Service,
			Telemetry: cfg.Telemetry,
			Server:    cfg.Server,
		},
		buildInfo,
		telemetry.WithLogger(logger),
	)
	if err != nil {
		return fmt.Errorf("initialize telemetry: %w", err)
	}
	defer func() {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.Telemetry.ShutdownTimeout)
		defer cancel()
		if shutErr := rt.Shutdown(shutdownCtx); shutErr != nil {
			logger.ErrorContext(shutdownCtx, "telemetry shutdown failed", slog.String("error", shutErr.Error()))
		}
	}()

	pool, err := repository.NewPool(ctx, cfg.Postgres, cfg.Service.Environment, cfg.Encryption)
	if err != nil {
		return fmt.Errorf("connect postgresql 19+: %w", err)
	}
	defer pool.Close()

	if _, baselineErr := repository.VerifyPostgresBaseline(ctx, pool); baselineErr != nil {
		return fmt.Errorf("verify postgresql 19+ baseline: %w", baselineErr)
	}

	kek, err := repository.DeriveKEK(cfg.Encryption)
	if err != nil {
		return fmt.Errorf("derive USER_ADMIN_KEK_FILE: %w", err)
	}

	keyRing, err := repository.LoadKeyRing(ctx, pool, kek)
	if err != nil {
		return fmt.Errorf("load user_admin encryption keyring: %w", err)
	}
	defer keyRing.Zeroize()

	auditRecorder, err := repository.NewAuditRecorder(keyRing, buildInfo.Version)
	if err != nil {
		return fmt.Errorf("create audit recorder: %w", err)
	}

	outboxStore, err := repository.NewOutboxStore(pool, keyRing)
	if err != nil {
		return fmt.Errorf("create outbox store: %w", err)
	}

	nc, js, err := outbox.ConnectNATS(cfg.Service.Environment, cfg.NATS, cfg.Encryption, logger)
	if err != nil {
		return fmt.Errorf("connect nats jetstream: %w", err)
	}
	defer nc.Close()

	jsPublisher, err := outbox.NewJetStreamPublisher(js, rt)
	if err != nil {
		return fmt.Errorf("create jetstream publisher: %w", err)
	}

	relay, err := outbox.NewRelay(outboxStore, jsPublisher, cfg.Outbox, logger, rt)
	if err != nil {
		return fmt.Errorf("create outbox relay: %w", err)
	}

	foundation, err := service.NewFoundation(repository.NewPoolTransactor(pool), auditRecorder, outboxStore)
	if err != nil {
		return fmt.Errorf("initialize service foundation: %w", err)
	}

	if regErr := service.RegisterReadinessChecks(rt, service.ReadinessDependencies{
		PostgresPing: func(checkCtx context.Context) error {
			return pool.Ping(checkCtx)
		},
		NATSPing: func(_ context.Context) error {
			if !nc.IsConnected() {
				return errors.New("nats connection is not connected")
			}
			return nil
		},
		KeyRingCheck: func(_ context.Context) error {
			if _, ok := keyRing.ActiveVersion(); !ok {
				return errors.New("no active user_admin encryption key loaded")
			}
			return nil
		},
	}); regErr != nil {
		return fmt.Errorf("register readiness checks: %w", regErr)
	}

	adminSrv, err := rt.NewAdminServer()
	if err != nil {
		return fmt.Errorf("create internal admin server: %w", err)
	}

	grpcSrv, err := transport.NewGRPCServer(cfg, buildInfo, foundation, logger, rt)
	if err != nil {
		return fmt.Errorf("create grpc server: %w", err)
	}

	if err := relay.Start(ctx); err != nil {
		return fmt.Errorf("start outbox relay: %w", err)
	}

	errCh := make(chan error, 2)
	go func() {
		errCh <- adminSrv.ListenAndServe(ctx)
	}()
	go func() {
		errCh <- grpcSrv.ListenAndServe(ctx)
	}()

	logger.InfoContext(ctx, "user-admin serving",
		slog.String("grpc_addr", grpcSrv.Addr()),
		slog.String("admin_addr", adminSrv.Addr()),
		slog.String("outbox_stream", cfg.Outbox.StreamName),
	)

	var serveErr error
	select {
	case <-ctx.Done():
		logger.InfoContext(context.Background(), "shutdown signal received; beginning graceful drain")
	case err := <-errCh:
		if err != nil {
			serveErr = err
		}
	}

	drainTimeout := cfg.Server.ShutdownTimeout
	if drainTimeout <= 0 {
		drainTimeout = 30 * time.Second
	}
	drainCtx, drainCancel := context.WithTimeout(context.Background(), drainTimeout)
	defer drainCancel()

	// Ordered ADR-0018 Eco Modus graceful drain:
	// 1. Flip /readyz & gRPC Health to NOT_SERVING immediately.
	// 2. Drain in-flight gRPC RPCs.
	// 3. Flush and stop transactional outbox relay.
	// 4. Drain NATS connection.
	// 5. Shut down internal /healthz /readyz /metrics admin server.
	rt.MarkNotReady()
	grpcSrv.MarkNotServing()

	var shutdownErrs []error
	if err := grpcSrv.Shutdown(drainCtx); err != nil {
		shutdownErrs = append(shutdownErrs, fmt.Errorf("grpc server shutdown: %w", err))
	}
	if err := relay.Shutdown(drainCtx); err != nil {
		shutdownErrs = append(shutdownErrs, fmt.Errorf("outbox relay shutdown: %w", err))
	}
	if err := nc.Drain(); err != nil {
		shutdownErrs = append(shutdownErrs, fmt.Errorf("nats drain: %w", err))
	}
	if err := adminSrv.Shutdown(drainCtx); err != nil {
		shutdownErrs = append(shutdownErrs, fmt.Errorf("admin server shutdown: %w", err))
	}

	return errors.Join(append([]error{serveErr}, shutdownErrs...)...)
}
