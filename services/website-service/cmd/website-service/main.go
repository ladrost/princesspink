// SPDX-License-Identifier: BSD-3-Clause

// Command website-service runs PrincessPink's Always-On Tier 0 pure-Go Static
// Website, Legal Pages & Authenticated /portal/* Snapshot microservice
// (ADR-0001, ADR-0012, ADR-0013, ADR-0014, ADR-0017, ADR-0018, ADR-0024,
// ADR-0025).
//
// Subcommands:
//
//   - serve: starts the internal Post-Quantum Hybrid mTLS gRPC server,
//     internal /healthz /readyz /metrics admin server, transactional outbox
//     relay onto NATS JetStream stream WEBSITE_EVENTS, and optional durable
//     GDPR erasure consumer on USERS_GOVERNANCE.
//   - migrate: verifies PostgreSQL 19+ baseline requirements, applies embedded
//     forward-only website.* SQL migrations idempotently, and initializes
//     website.encryption_keys from WEBSITE_KEK_FILE.
//   - bootstrap: idempotently seeds the three protected public system pages
//     (landing, imprint, privacy) and initial authenticated /pages/methodology
//     overview without overwriting operator-edited pages.
//   - healthcheck: probes the local loopback /readyz HTTP endpoint for
//     shell-less distroless container healthchecks.
//   - version: prints embedded semantic build metadata.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc"

	sharedcfg "github.com/ladrost/princesspink/libs/config"
	sharedcrypto "github.com/ladrost/princesspink/libs/crypto"
	"github.com/ladrost/princesspink/libs/logging"
	chatv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/chat/v1"
	useradminv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/useradmin/v1"
	"github.com/ladrost/princesspink/libs/telemetry"
	"github.com/ladrost/princesspink/libs/uuid"
	svccfg "github.com/ladrost/princesspink/services/website-service/internal/config"
	"github.com/ladrost/princesspink/services/website-service/internal/domain"
	"github.com/ladrost/princesspink/services/website-service/internal/outbox"
	"github.com/ladrost/princesspink/services/website-service/internal/repository"
	"github.com/ladrost/princesspink/services/website-service/internal/service"
	"github.com/ladrost/princesspink/services/website-service/internal/transport"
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
		if _, writeErr := fmt.Fprintf(os.Stderr, "website-service: %v\n", err); writeErr != nil {
			os.Exit(1)
		}
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, stdout io.Writer) error {
	subcmd := "serve"
	var subArgs []string
	if len(args) > 0 {
		subcmd = args[0]
		subArgs = args[1:]
	}

	buildInfo := sharedcfg.NewBuildInfo(Version, Commit, BuildDate)

	switch subcmd {
	case "version", "--version", "-v":
		_, err := fmt.Fprintf(stdout, "website-service version=%s commit=%s build_date=%s\n",
			buildInfo.Version, buildInfo.Commit, buildInfo.BuildDate)
		return err
	case "migrate":
		return runMigrate(ctx, subArgs, stdout, buildInfo)
	case "bootstrap":
		return runBootstrap(ctx, subArgs, stdout, buildInfo)
	case "healthcheck":
		return runHealthcheck(ctx, subArgs)
	case "serve":
		return runServe(ctx, subArgs, buildInfo)
	default:
		return fmt.Errorf("unknown subcommand %q (expected one of: serve, migrate, bootstrap, healthcheck, version)", subcmd)
	}
}

func runHealthcheck(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("healthcheck", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	var (
		port    int
		timeout time.Duration
	)
	fs.IntVar(&port, "port", 9090, "Loopback admin port serving /readyz")
	fs.DurationVar(&timeout, "timeout", 3*time.Second, "Healthcheck HTTP probe timeout")
	if err := fs.Parse(args); err != nil {
		return fmt.Errorf("parse healthcheck flags: %w", err)
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("healthcheck does not accept positional arguments: %v", fs.Args())
	}
	if port < 1 || port > 65535 {
		return fmt.Errorf("invalid healthcheck port %d", port)
	}
	if timeout <= 0 {
		return fmt.Errorf("healthcheck timeout %s must be positive", timeout)
	}

	probeCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	target := url.URL{
		Scheme: "http",
		Host:   net.JoinHostPort("127.0.0.1", strconv.Itoa(port)),
		Path:   "/readyz",
	}
	req, err := http.NewRequestWithContext(probeCtx, http.MethodGet, target.String(), http.NoBody)
	if err != nil {
		return fmt.Errorf("build healthcheck request: %w", err)
	}
	client := &http.Client{Timeout: timeout}
	defer client.CloseIdleConnections()

	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("probe %s: %w", target.String(), err)
	}
	_, drainErr := io.Copy(io.Discard, resp.Body)
	closeErr := resp.Body.Close()
	if drainErr != nil {
		return fmt.Errorf("drain healthcheck response body: %w", drainErr)
	}
	if closeErr != nil {
		return fmt.Errorf("close healthcheck response body: %w", closeErr)
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("healthcheck %s returned status %d", target.String(), resp.StatusCode)
	}
	return nil
}

func runMigrate(ctx context.Context, args []string, stdout io.Writer, buildInfo sharedcfg.BuildInfo) error {
	if len(args) > 0 {
		return fmt.Errorf("migrate subcommand does not accept positional flags or arguments")
	}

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
		return fmt.Errorf("migrate website schema: %w", err)
	}

	_, err = fmt.Fprintf(stdout, "website-service migrate completed applied=%d active_key_version=%d pg_version=%d\n",
		len(report.AppliedVersions), report.ActiveSchemaKey.KeyVersion, report.Baseline.ServerVersionNum)
	return err
}

func runBootstrap(ctx context.Context, args []string, stdout io.Writer, buildInfo sharedcfg.BuildInfo) error {
	if len(args) > 0 {
		return fmt.Errorf("bootstrap subcommand does not accept positional flags or arguments")
	}

	cfg, err := svccfg.LoadBootstrap(ctx)
	if err != nil {
		return fmt.Errorf("load bootstrap configuration: %w", err)
	}

	logger, _, err := logging.New(logging.Config{
		Log:     cfg.Log,
		Service: cfg.Service,
		Build:   buildInfo,
	})
	if err != nil {
		return fmt.Errorf("initialize logger: %w", err)
	}

	pool, keyRing, err := openPoolAndKeyRing(ctx, cfg.Postgres, cfg.Service.Environment, cfg.Encryption)
	if err != nil {
		return err
	}
	defer pool.Close()
	defer keyRing.Zeroize()

	pageRepo, err := repository.NewPageRepository(pool, keyRing, nil)
	if err != nil {
		return fmt.Errorf("initialize page repository: %w", err)
	}

	report, err := service.Bootstrap(ctx, pageRepo, domain.NewMarkdownCompiler(), buildInfo.Version, logger)
	if err != nil {
		return fmt.Errorf("bootstrap website pages: %w", err)
	}

	createdCount := 0
	for _, p := range report.Pages {
		if p.Created {
			createdCount++
		}
	}
	_, err = fmt.Fprintf(stdout, "website-service bootstrap completed seeded_pages=%d newly_created=%d\n",
		len(report.Pages), createdCount)
	return err
}

func runServe(ctx context.Context, args []string, buildInfo sharedcfg.BuildInfo) error {
	if len(args) > 0 {
		return fmt.Errorf("serve subcommand does not accept positional arguments")
	}

	cfg, err := svccfg.Load(ctx)
	if err != nil {
		return fmt.Errorf("load runtime configuration: %w", err)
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
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if shutErr := rt.Shutdown(shutdownCtx); shutErr != nil {
			logger.ErrorContext(shutdownCtx, "telemetry shutdown failed", slog.String("error", shutErr.Error()))
		}
	}()

	pool, keyRing, err := openPoolAndKeyRing(ctx, cfg.Postgres, cfg.Service.Environment, cfg.Encryption)
	if err != nil {
		return err
	}
	defer pool.Close()
	defer keyRing.Zeroize()

	outboxStore, err := repository.NewOutboxStore(pool, keyRing)
	if err != nil {
		return fmt.Errorf("initialize outbox store: %w", err)
	}
	pageRepo, err := repository.NewPageRepository(pool, keyRing, outboxStore)
	if err != nil {
		return fmt.Errorf("initialize page repository: %w", err)
	}
	snapshotRepo, err := repository.NewSnapshotRepository(pool, keyRing, outboxStore)
	if err != nil {
		return fmt.Errorf("initialize snapshot repository: %w", err)
	}

	nc, js, err := outbox.ConnectNATS(cfg.Service.Environment, cfg.NATS, cfg.Encryption, logger)
	if err != nil {
		return fmt.Errorf("connect nats jetstream: %w", err)
	}
	defer nc.Close()

	streamReplicas := 1
	if cfg.Service.Environment == sharedcfg.EnvironmentStaging || cfg.Service.Environment == sharedcfg.EnvironmentProd {
		streamReplicas = 3
	}
	if _, streamErr := outbox.EnsureWebsiteStream(ctx, js, cfg.Outbox.StreamName, streamReplicas); streamErr != nil {
		return fmt.Errorf("ensure website jetstream stream: %w", streamErr)
	}

	jsPublisher, err := outbox.NewJetStreamPublisher(js, rt)
	if err != nil {
		return fmt.Errorf("initialize jetstream publisher: %w", err)
	}
	relay, err := outbox.NewRelay(outboxStore, jsPublisher, cfg.Outbox, logger, rt)
	if err != nil {
		return fmt.Errorf("initialize outbox relay: %w", err)
	}

	clientTLS := service.BuildClientTLSConfig(cfg.Upstreams, cfg.Server, cfg.Encryption)

	var (
		authorizer    service.Authorizer = unconfiguredAuthorizer{}
		gdprAckClient service.GdprAckClient
		dialConns     []*grpc.ClientConn
		svcOpts       = []service.WebsiteServiceOption{
			service.WithOutboxNotify(relay.Notify),
		}
	)
	defer func() {
		for _, conn := range dialConns {
			if closeErr := conn.Close(); closeErr != nil {
				logger.WarnContext(context.Background(), "failed to close upstream gRPC connection", slog.String("error", closeErr.Error()))
			}
		}
	}()

	if target := strings.TrimSpace(cfg.Upstreams.UserAdminTarget); target != "" {
		uaConn, dialErr := service.DialGRPCClient(target, cfg.Service.Environment, buildInfo.Version, cfg.Upstreams.CallTimeout, clientTLS, rt)
		if dialErr != nil {
			return fmt.Errorf("dial user-admin gRPC target %q: %w", target, dialErr)
		}
		dialConns = append(dialConns, uaConn)

		authzClient, authzErr := service.NewUserAdminAuthorizer(useradminv1.NewAuthorizationServiceClient(uaConn))
		if authzErr != nil {
			return authzErr
		}
		authorizer = authzClient

		ackClient, ackErr := service.NewUserAdminGdprAckClient(useradminv1.NewGdprServiceClient(uaConn))
		if ackErr != nil {
			return ackErr
		}
		gdprAckClient = ackClient
	} else {
		logger.WarnContext(ctx, "USER_ADMIN_GRPC_TARGET unset in local mode; authenticated RBAC mutations and custom pages will fail closed")
	}

	if target := strings.TrimSpace(cfg.Upstreams.ChatWorldRegistryTarget); target != "" {
		chatConn, dialErr := service.DialGRPCClient(target, cfg.Service.Environment, buildInfo.Version, cfg.Portal.RefreshTimeout, clientTLS, rt)
		if dialErr != nil {
			return fmt.Errorf("dial chat-world-registry gRPC target %q: %w", target, dialErr)
		}
		dialConns = append(dialConns, chatConn)

		fetcher, fetchErr := service.NewChatWorldRegistryPortalFetcher(chatv1.NewChatWorldRegistryServiceClient(chatConn))
		if fetchErr != nil {
			return fetchErr
		}
		svcOpts = append(svcOpts, service.WithPortalFetcher(domain.PortalWidgetWorldChatDirectory, fetcher))
	}

	websiteSvc, err := service.NewWebsiteService(
		pageRepo,
		snapshotRepo,
		authorizer,
		cfg.Portal,
		cfg.Upstreams.AdminMFARequired(),
		buildInfo.Version,
		logger,
		rt,
		svcOpts...,
	)
	if err != nil {
		return fmt.Errorf("initialize website service: %w", err)
	}

	var gdprConsumer *service.GDPRErasureConsumer
	if cfg.GDPRConsumer.IsEnabled() && gdprAckClient != nil {
		consumer, consErr := service.NewGDPRErasureConsumer(js, pageRepo, gdprAckClient, cfg.GDPRConsumer, buildInfo.Version, logger, rt)
		if consErr != nil {
			return fmt.Errorf("initialize gdpr erasure consumer: %w", consErr)
		}
		gdprConsumer = consumer
	}

	if readyErr := registerReadinessChecks(rt, pool, nc, keyRing); readyErr != nil {
		return fmt.Errorf("register readiness checks: %w", readyErr)
	}

	adminSrv, err := rt.NewAdminServer()
	if err != nil {
		return fmt.Errorf("create internal admin server: %w", err)
	}
	grpcSrv, err := transport.NewGRPCServer(cfg, buildInfo, websiteSvc, logger, rt)
	if err != nil {
		return fmt.Errorf("create grpc server: %w", err)
	}

	return runServeLifecycle(ctx, serveLifecycleConfig{
		Runtime:          rt,
		AdminServer:      adminSrv,
		GRPCServer:       grpcSrv,
		OutboxRelay:      relay,
		GDPRConsumer:     gdprConsumer,
		DrainNATS:        nc.Drain,
		ShutdownTimeout:  cfg.Server.ShutdownTimeout,
		OutboxStreamName: cfg.Outbox.StreamName,
		Logger:           logger,
	})
}

func openPoolAndKeyRing(
	ctx context.Context,
	pgCfg sharedcfg.PostgresConfig,
	env sharedcfg.Environment,
	encCfg sharedcfg.EncryptionConfig,
) (*pgxpool.Pool, *sharedcrypto.KeyRing, error) {
	pool, err := repository.NewPool(ctx, pgCfg, env, encCfg)
	if err != nil {
		return nil, nil, fmt.Errorf("connect postgresql 19+: %w", err)
	}
	cleanupPool := true
	defer func() {
		if cleanupPool {
			pool.Close()
		}
	}()

	if _, baselineErr := repository.VerifyPostgresBaseline(ctx, pool); baselineErr != nil {
		return nil, nil, fmt.Errorf("verify postgresql 19+ baseline: %w", baselineErr)
	}

	kek, err := repository.DeriveKEK(encCfg)
	if err != nil {
		return nil, nil, fmt.Errorf("derive WEBSITE_KEK_FILE: %w", err)
	}

	keyRing, err := repository.LoadKeyRing(ctx, pool, kek)
	if err != nil {
		return nil, nil, fmt.Errorf("load website encryption keyring: %w", err)
	}

	cleanupPool = false
	return pool, keyRing, nil
}

func registerReadinessChecks(
	rt *telemetry.Runtime,
	pool *pgxpool.Pool,
	nc interface{ IsConnected() bool },
	keyRing *sharedcrypto.KeyRing,
) error {
	if err := rt.Probes().RegisterReadinessCheck("postgres", func(checkCtx context.Context) error {
		return pool.Ping(checkCtx)
	}); err != nil {
		return err
	}
	if err := rt.Probes().RegisterReadinessCheck("nats", func(_ context.Context) error {
		if !nc.IsConnected() {
			return errors.New("nats connection is not connected")
		}
		return nil
	}); err != nil {
		return err
	}
	return rt.Probes().RegisterReadinessCheck("encryption_keyring", func(_ context.Context) error {
		if _, ok := keyRing.ActiveVersion(); !ok {
			return errors.New("no active website encryption key loaded")
		}
		return nil
	})
}

type unconfiguredAuthorizer struct{}

func (unconfiguredAuthorizer) AuthorizeAction(
	_ context.Context,
	_ domain.Actor,
	_ useradminv1.AuthorizationAction,
	_ *uuid.UUID,
	_ bool,
) (domain.Role, error) {
	return "", fmt.Errorf("%w: user-admin authorization target is not configured", domain.ErrPermissionDenied)
}

type lifecycleWorker interface {
	Start(ctx context.Context) error
	Shutdown(ctx context.Context) error
}

type serveRuntimeServer interface {
	Addr() string
	Serve(ln net.Listener) error
	Shutdown(ctx context.Context) error
}

type serveGRPCServer interface {
	serveRuntimeServer
	MarkNotServing()
}

type serveLifecycleConfig struct {
	Runtime          *telemetry.Runtime
	AdminServer      serveRuntimeServer
	GRPCServer       serveGRPCServer
	OutboxRelay      lifecycleWorker
	GDPRConsumer     lifecycleWorker
	DrainNATS        func() error
	ShutdownTimeout  time.Duration
	OutboxStreamName string
	Logger           *slog.Logger
}

func runServeLifecycle(ctx context.Context, lc serveLifecycleConfig) error {
	if ctx == nil {
		ctx = context.Background()
	}
	logger := lc.Logger
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}

	var listenCfg net.ListenConfig
	adminLn, err := listenCfg.Listen(ctx, "tcp", lc.AdminServer.Addr())
	if err != nil {
		return fmt.Errorf("listen internal admin server %s: %w", lc.AdminServer.Addr(), err)
	}
	grpcLn, err := listenCfg.Listen(ctx, "tcp", lc.GRPCServer.Addr())
	if err != nil {
		return errors.Join(fmt.Errorf("listen grpc server %s: %w", lc.GRPCServer.Addr(), err), adminLn.Close())
	}

	if lc.OutboxRelay != nil {
		if err := lc.OutboxRelay.Start(ctx); err != nil {
			return errors.Join(fmt.Errorf("start outbox relay: %w", err), grpcLn.Close(), adminLn.Close())
		}
	}
	if lc.GDPRConsumer != nil {
		if err := lc.GDPRConsumer.Start(ctx); err != nil {
			logger.WarnContext(ctx, "gdpr erasure consumer could not attach yet (USERS_GOVERNANCE stream missing); continuing without consumer",
				slog.String("error", err.Error()),
			)
			lc.GDPRConsumer = nil
		}
	}

	errCh := make(chan error, 2)
	var serverWG sync.WaitGroup
	serverWG.Add(2)
	go func() {
		defer serverWG.Done()
		errCh <- lc.AdminServer.Serve(adminLn)
	}()
	go func() {
		defer serverWG.Done()
		errCh <- lc.GRPCServer.Serve(grpcLn)
	}()

	logger.InfoContext(ctx, "website-service serving",
		slog.String("grpc_addr", grpcLn.Addr().String()),
		slog.String("admin_addr", adminLn.Addr().String()),
		slog.String("outbox_stream", lc.OutboxStreamName),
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

	drainTimeout := lc.ShutdownTimeout
	if drainTimeout <= 0 {
		drainTimeout = 30 * time.Second
	}
	drainCtx, drainCancel := context.WithTimeout(context.Background(), drainTimeout)
	defer drainCancel()

	if lc.Runtime != nil {
		lc.Runtime.MarkNotReady()
	}
	lc.GRPCServer.MarkNotServing()

	var shutdownErrs []error
	if err := lc.GRPCServer.Shutdown(drainCtx); err != nil {
		shutdownErrs = append(shutdownErrs, fmt.Errorf("grpc server shutdown: %w", err))
	}
	if lc.GDPRConsumer != nil {
		if err := lc.GDPRConsumer.Shutdown(drainCtx); err != nil {
			shutdownErrs = append(shutdownErrs, fmt.Errorf("gdpr consumer shutdown: %w", err))
		}
	}
	if lc.OutboxRelay != nil {
		if err := lc.OutboxRelay.Shutdown(drainCtx); err != nil {
			shutdownErrs = append(shutdownErrs, fmt.Errorf("outbox relay shutdown: %w", err))
		}
	}
	if lc.DrainNATS != nil {
		if err := lc.DrainNATS(); err != nil {
			shutdownErrs = append(shutdownErrs, fmt.Errorf("nats drain: %w", err))
		}
	}
	if err := lc.AdminServer.Shutdown(drainCtx); err != nil {
		shutdownErrs = append(shutdownErrs, fmt.Errorf("admin server shutdown: %w", err))
	}

	serverWG.Wait()
	close(errCh)
	for extraErr := range errCh {
		if extraErr != nil && serveErr == nil {
			serveErr = extraErr
		}
	}

	return errors.Join(append([]error{serveErr}, shutdownErrs...)...)
}
