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
	"os"
	"os/signal"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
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
	endpointURL, timeout, err := parseHealthcheckFlags(args)
	if err != nil {
		return err
	}
	return probeReadyzEndpoint(ctx, endpointURL, timeout)
}

func parseHealthcheckFlags(args []string) (string, time.Duration, error) {
	fs := flag.NewFlagSet("healthcheck", flag.ContinueOnError)
	fs.SetOutput(io.Discard)

	port := fs.Int("port", 9090, "Loopback admin port serving /readyz")
	timeout := fs.Duration("timeout", 3*time.Second, "Healthcheck HTTP probe timeout")
	if err := fs.Parse(args); err != nil {
		return "", 0, fmt.Errorf("parse healthcheck flags: %w", err)
	}
	if fs.NArg() > 0 {
		return "", 0, fmt.Errorf("healthcheck does not accept positional arguments: %v", fs.Args())
	}
	if *port < 1 || *port > 65535 {
		return "", 0, fmt.Errorf("invalid healthcheck port %d", *port)
	}
	if *timeout <= 0 {
		return "", 0, fmt.Errorf("healthcheck timeout %s must be positive", *timeout)
	}
	return fmt.Sprintf("http://127.0.0.1:%d/readyz", *port), *timeout, nil
}

func probeReadyzEndpoint(ctx context.Context, endpointURL string, timeout time.Duration) error {
	probeCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	req, err := http.NewRequestWithContext(probeCtx, http.MethodGet, endpointURL, http.NoBody)
	if err != nil {
		return fmt.Errorf("build healthcheck request: %w", err)
	}

	httpClient := &http.Client{Timeout: timeout}
	defer httpClient.CloseIdleConnections()

	resp, err := httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("probe %s: %w", endpointURL, err)
	}
	snippet, readErr := io.ReadAll(io.LimitReader(resp.Body, 4096))
	closeErr := resp.Body.Close()
	if readErr != nil {
		return fmt.Errorf("read healthcheck response body: %w", readErr)
	}
	if closeErr != nil {
		return fmt.Errorf("close healthcheck response body: %w", closeErr)
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("healthcheck %s returned status %d (%s)", endpointURL, resp.StatusCode, strings.TrimSpace(string(snippet)))
	}
	return nil
}

func newCommandLogger(logCfg sharedcfg.LogConfig, svcInfo sharedcfg.ServiceInfo, buildInfo sharedcfg.BuildInfo) (*slog.Logger, error) {
	logger, _, err := logging.New(logging.Config{
		Log:     logCfg,
		Service: svcInfo,
		Build:   buildInfo,
	})
	if err != nil {
		return nil, fmt.Errorf("initialize logger: %w", err)
	}
	return logger, nil
}

func runMigrate(ctx context.Context, args []string, stdout io.Writer, buildInfo sharedcfg.BuildInfo) error {
	if len(args) > 0 {
		return fmt.Errorf("migrate subcommand does not accept positional flags or arguments")
	}

	cfg, err := svccfg.LoadMigrate(ctx)
	if err != nil {
		return fmt.Errorf("load migrate configuration: %w", err)
	}

	report, err := executeSchemaMigration(ctx, cfg, buildInfo)
	if err != nil {
		return err
	}

	_, err = fmt.Fprintf(stdout, "website-service migrate completed applied=%d active_key_version=%d pg_version=%d\n",
		len(report.AppliedVersions), report.ActiveSchemaKey.KeyVersion, report.Baseline.ServerVersionNum)
	return err
}

func executeSchemaMigration(ctx context.Context, cfg svccfg.MigrateConfig, buildInfo sharedcfg.BuildInfo) (repository.MigrationReport, error) {
	logger, err := newCommandLogger(cfg.Log, cfg.Service, buildInfo)
	if err != nil {
		return repository.MigrationReport{}, err
	}

	pool, err := repository.NewPool(ctx, cfg.Postgres, cfg.Service.Environment, cfg.Encryption)
	if err != nil {
		return repository.MigrationReport{}, fmt.Errorf("connect postgresql 19+: %w", err)
	}
	defer pool.Close()

	report, err := repository.Migrate(ctx, pool, cfg.Encryption, logger)
	if err != nil {
		return repository.MigrationReport{}, fmt.Errorf("migrate website schema: %w", err)
	}
	return report, nil
}

func runBootstrap(ctx context.Context, args []string, stdout io.Writer, buildInfo sharedcfg.BuildInfo) error {
	if len(args) > 0 {
		return fmt.Errorf("bootstrap subcommand does not accept positional flags or arguments")
	}

	cfg, err := svccfg.LoadBootstrap(ctx)
	if err != nil {
		return fmt.Errorf("load bootstrap configuration: %w", err)
	}

	logger, err := newCommandLogger(cfg.Log, cfg.Service, buildInfo)
	if err != nil {
		return err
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

	app, cleanup, err := buildWebsiteApp(ctx, cfg, buildInfo)
	if err != nil {
		return err
	}
	defer cleanup()

	return app.run(ctx)
}

func initObservability(
	ctx context.Context,
	cfg svccfg.Config,
	buildInfo sharedcfg.BuildInfo,
) (*slog.Logger, *telemetry.Runtime, func(), error) {
	logger, err := newCommandLogger(cfg.Log, cfg.Service, buildInfo)
	if err != nil {
		return nil, nil, nil, err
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
		return nil, nil, nil, fmt.Errorf("initialize telemetry: %w", err)
	}

	cleanup := func() {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if shutErr := rt.Shutdown(shutdownCtx); shutErr != nil {
			logger.ErrorContext(shutdownCtx, "telemetry shutdown failed", slog.String("error", shutErr.Error()))
		}
	}
	return logger, rt, cleanup, nil
}

type outboxStack struct {
	outboxStore  *repository.OutboxStore
	pageRepo     *repository.PageRepository
	snapshotRepo *repository.SnapshotRepository
	nc           *nats.Conn
	js           jetstream.JetStream
	relay        *outbox.Relay
}

func initOutboxStack(
	ctx context.Context,
	cfg svccfg.Config,
	pool *pgxpool.Pool,
	keyRing *sharedcrypto.KeyRing,
	logger *slog.Logger,
	rt *telemetry.Runtime,
) (outboxStack, error) {
	outboxStore, err := repository.NewOutboxStore(pool, keyRing)
	if err != nil {
		return outboxStack{}, fmt.Errorf("initialize outbox store: %w", err)
	}
	pageRepo, err := repository.NewPageRepository(pool, keyRing, outboxStore)
	if err != nil {
		return outboxStack{}, fmt.Errorf("initialize page repository: %w", err)
	}
	snapshotRepo, err := repository.NewSnapshotRepository(pool, keyRing, outboxStore)
	if err != nil {
		return outboxStack{}, fmt.Errorf("initialize snapshot repository: %w", err)
	}

	nc, js, err := outbox.ConnectNATS(cfg.Service.Environment, cfg.NATS, cfg.Encryption, logger)
	if err != nil {
		return outboxStack{}, fmt.Errorf("connect nats jetstream: %w", err)
	}

	streamReplicas := 1
	if cfg.Service.Environment == sharedcfg.EnvironmentStaging || cfg.Service.Environment == sharedcfg.EnvironmentProd {
		streamReplicas = 3
	}
	if _, streamErr := outbox.EnsureWebsiteStream(ctx, js, cfg.Outbox.StreamName, streamReplicas); streamErr != nil {
		nc.Close()
		return outboxStack{}, fmt.Errorf("ensure website jetstream stream: %w", streamErr)
	}

	jsPublisher, err := outbox.NewJetStreamPublisher(js, rt)
	if err != nil {
		nc.Close()
		return outboxStack{}, fmt.Errorf("initialize jetstream publisher: %w", err)
	}
	relay, err := outbox.NewRelay(outboxStore, jsPublisher, cfg.Outbox, logger, rt)
	if err != nil {
		nc.Close()
		return outboxStack{}, fmt.Errorf("initialize outbox relay: %w", err)
	}

	return outboxStack{
		outboxStore:  outboxStore,
		pageRepo:     pageRepo,
		snapshotRepo: snapshotRepo,
		nc:           nc,
		js:           js,
		relay:        relay,
	}, nil
}

type upstreamWiring struct {
	authorizer    service.Authorizer
	gdprAckClient service.GdprAckClient
	serviceOpts   []service.WebsiteServiceOption
	closeConns    func()
}

func wireUpstreamClients(
	ctx context.Context,
	cfg svccfg.Config,
	serviceVersion string,
	rt *telemetry.Runtime,
	logger *slog.Logger,
) (upstreamWiring, error) {
	clientTLS := service.BuildClientTLSConfig(cfg.Upstreams, cfg.Server, cfg.Encryption)
	var dialConns []*grpc.ClientConn
	closeConns := func() {
		for _, conn := range dialConns {
			if closeErr := conn.Close(); closeErr != nil {
				logger.WarnContext(context.Background(), "failed to close upstream gRPC connection", slog.String("error", closeErr.Error()))
			}
		}
	}

	wiring := upstreamWiring{
		authorizer: unconfiguredAuthorizer{},
		closeConns: closeConns,
	}

	if target := strings.TrimSpace(cfg.Upstreams.UserAdminTarget); target != "" {
		uaConn, dialErr := service.DialGRPCClient(target, cfg.Service.Environment, serviceVersion, cfg.Upstreams.CallTimeout, clientTLS, rt)
		if dialErr != nil {
			closeConns()
			return upstreamWiring{}, fmt.Errorf("dial user-admin gRPC target %q: %w", target, dialErr)
		}
		dialConns = append(dialConns, uaConn)

		authzClient, authzErr := service.NewUserAdminAuthorizer(useradminv1.NewAuthorizationServiceClient(uaConn))
		if authzErr != nil {
			closeConns()
			return upstreamWiring{}, authzErr
		}
		ackClient, ackErr := service.NewUserAdminGdprAckClient(useradminv1.NewGdprServiceClient(uaConn))
		if ackErr != nil {
			closeConns()
			return upstreamWiring{}, ackErr
		}
		wiring.authorizer = authzClient
		wiring.gdprAckClient = ackClient
	} else {
		logger.WarnContext(ctx, "USER_ADMIN_GRPC_TARGET unset in local mode; authenticated RBAC mutations and custom pages will fail closed")
	}

	if target := strings.TrimSpace(cfg.Upstreams.ChatWorldRegistryTarget); target != "" {
		chatConn, dialErr := service.DialGRPCClient(target, cfg.Service.Environment, serviceVersion, cfg.Portal.RefreshTimeout, clientTLS, rt)
		if dialErr != nil {
			closeConns()
			return upstreamWiring{}, fmt.Errorf("dial chat-world-registry gRPC target %q: %w", target, dialErr)
		}
		dialConns = append(dialConns, chatConn)

		fetcher, fetchErr := service.NewChatWorldRegistryPortalFetcher(chatv1.NewChatWorldRegistryServiceClient(chatConn))
		if fetchErr != nil {
			closeConns()
			return upstreamWiring{}, fetchErr
		}
		wiring.serviceOpts = append(wiring.serviceOpts, service.WithPortalFetcher(domain.PortalWidgetWorldChatDirectory, fetcher))
	}

	return wiring, nil
}

func buildWebsiteApp(ctx context.Context, cfg svccfg.Config, buildInfo sharedcfg.BuildInfo) (*websiteApp, func(), error) {
	logger, rt, stopTelemetry, err := initObservability(ctx, cfg, buildInfo)
	if err != nil {
		return nil, nil, err
	}

	var cleanups []func()
	cleanups = append(cleanups, stopTelemetry)
	runCleanups := func() {
		for _, fn := range slices.Backward(cleanups) {
			fn()
		}
	}

	pool, keyRing, err := openPoolAndKeyRing(ctx, cfg.Postgres, cfg.Service.Environment, cfg.Encryption)
	if err != nil {
		runCleanups()
		return nil, nil, err
	}
	cleanups = append(cleanups, pool.Close, keyRing.Zeroize)

	stack, err := initOutboxStack(ctx, cfg, pool, keyRing, logger, rt)
	if err != nil {
		runCleanups()
		return nil, nil, err
	}
	cleanups = append(cleanups, stack.nc.Close)

	wiring, err := wireUpstreamClients(ctx, cfg, buildInfo.Version, rt, logger)
	if err != nil {
		runCleanups()
		return nil, nil, err
	}
	cleanups = append(cleanups, wiring.closeConns)

	svcOpts := append([]service.WebsiteServiceOption{service.WithOutboxNotify(stack.relay.Notify)}, wiring.serviceOpts...)
	websiteSvc, err := service.NewWebsiteService(
		stack.pageRepo,
		stack.snapshotRepo,
		wiring.authorizer,
		cfg.Portal,
		cfg.Upstreams.AdminMFARequired(),
		buildInfo.Version,
		logger,
		rt,
		svcOpts...,
	)
	if err != nil {
		runCleanups()
		return nil, nil, fmt.Errorf("initialize website service: %w", err)
	}

	var gdprConsumer *service.GDPRErasureConsumer
	if cfg.GDPRConsumer.IsEnabled() && wiring.gdprAckClient != nil {
		consumer, consErr := service.NewGDPRErasureConsumer(stack.js, stack.pageRepo, wiring.gdprAckClient, cfg.GDPRConsumer, buildInfo.Version, logger, rt)
		if consErr != nil {
			runCleanups()
			return nil, nil, fmt.Errorf("initialize gdpr erasure consumer: %w", consErr)
		}
		gdprConsumer = consumer
	}

	if readyErr := registerReadinessChecks(rt, pool, stack.nc, keyRing); readyErr != nil {
		runCleanups()
		return nil, nil, fmt.Errorf("register readiness checks: %w", readyErr)
	}

	adminSrv, err := rt.NewAdminServer()
	if err != nil {
		runCleanups()
		return nil, nil, fmt.Errorf("create internal admin server: %w", err)
	}
	grpcSrv, err := transport.NewGRPCServer(cfg, buildInfo, websiteSvc, logger, rt)
	if err != nil {
		runCleanups()
		return nil, nil, fmt.Errorf("create grpc server: %w", err)
	}

	app := &websiteApp{
		runtime:          rt,
		adminServer:      adminSrv,
		grpcServer:       grpcSrv,
		outboxRelay:      stack.relay,
		gdprConsumer:     gdprConsumer,
		drainNATS:        stack.nc.Drain,
		logger:           logger,
		outboxStreamName: cfg.Outbox.StreamName,
		shutdownTimeout:  cfg.Server.ShutdownTimeout,
	}
	return app, runCleanups, nil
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

type websiteApp struct {
	runtime          *telemetry.Runtime
	adminServer      serveRuntimeServer
	grpcServer       serveGRPCServer
	outboxRelay      lifecycleWorker
	gdprConsumer     lifecycleWorker
	drainNATS        func() error
	logger           *slog.Logger
	outboxStreamName string
	shutdownTimeout  time.Duration
}

type drainStep struct {
	label string
	stop  func(context.Context) error
}

func (a *websiteApp) run(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	logger := a.logger
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}

	adminLn, grpcLn, err := bindServerListeners(ctx, a.adminServer.Addr(), a.grpcServer.Addr())
	if err != nil {
		return err
	}

	if startErr := a.startBackgroundWorkers(ctx, logger); startErr != nil {
		return errors.Join(startErr, grpcLn.Close(), adminLn.Close())
	}

	errCh := make(chan error, 2)
	var wg sync.WaitGroup
	wg.Go(func() { errCh <- a.adminServer.Serve(adminLn) })
	wg.Go(func() { errCh <- a.grpcServer.Serve(grpcLn) })

	logger.InfoContext(ctx, "website-service serving",
		slog.String("grpc_addr", grpcLn.Addr().String()),
		slog.String("admin_addr", adminLn.Addr().String()),
		slog.String("outbox_stream", a.outboxStreamName),
	)

	serveErr := waitForServeTermination(ctx, errCh, logger)
	return a.drainAndCollectErrors(serveErr, &wg, errCh)
}

func bindServerListeners(ctx context.Context, adminAddr, grpcAddr string) (net.Listener, net.Listener, error) {
	var lc net.ListenConfig
	adminLn, err := lc.Listen(ctx, "tcp", adminAddr)
	if err != nil {
		return nil, nil, fmt.Errorf("listen internal admin server %s: %w", adminAddr, err)
	}
	grpcLn, err := lc.Listen(ctx, "tcp", grpcAddr)
	if err != nil {
		return nil, nil, errors.Join(fmt.Errorf("listen grpc server %s: %w", grpcAddr, err), adminLn.Close())
	}
	return adminLn, grpcLn, nil
}

func (a *websiteApp) startBackgroundWorkers(ctx context.Context, logger *slog.Logger) error {
	if a.outboxRelay != nil {
		if err := a.outboxRelay.Start(ctx); err != nil {
			return fmt.Errorf("start outbox relay: %w", err)
		}
	}
	if a.gdprConsumer != nil {
		if err := a.gdprConsumer.Start(ctx); err != nil {
			logger.WarnContext(ctx, "gdpr erasure consumer could not attach yet (USERS_GOVERNANCE stream missing); continuing without consumer",
				slog.String("error", err.Error()),
			)
			a.gdprConsumer = nil
		}
	}
	return nil
}

func waitForServeTermination(ctx context.Context, errCh <-chan error, logger *slog.Logger) error {
	select {
	case <-ctx.Done():
		logger.InfoContext(context.Background(), "shutdown signal received; beginning graceful drain")
		return nil
	case err := <-errCh:
		return err
	}
}

func (a *websiteApp) drainAndCollectErrors(serveErr error, wg *sync.WaitGroup, errCh chan error) error {
	timeout := a.shutdownTimeout
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	drainCtx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	if a.runtime != nil {
		a.runtime.MarkNotReady()
	}
	a.grpcServer.MarkNotServing()

	errs := []error{serveErr}
	for _, step := range a.shutdownSequence() {
		if step.stop == nil {
			continue
		}
		if err := step.stop(drainCtx); err != nil {
			errs = append(errs, fmt.Errorf("%s shutdown: %w", step.label, err))
		}
	}

	wg.Wait()
	close(errCh)
	for remaining := range errCh {
		if remaining != nil {
			errs = append(errs, remaining)
		}
	}
	return errors.Join(errs...)
}

func (a *websiteApp) shutdownSequence() []drainStep {
	steps := []drainStep{
		{label: "grpc server", stop: a.grpcServer.Shutdown},
	}
	if a.gdprConsumer != nil {
		steps = append(steps, drainStep{label: "gdpr consumer", stop: a.gdprConsumer.Shutdown})
	}
	if a.outboxRelay != nil {
		steps = append(steps, drainStep{label: "outbox relay", stop: a.outboxRelay.Shutdown})
	}
	if a.drainNATS != nil {
		steps = append(steps, drainStep{label: "nats", stop: func(_ context.Context) error { return a.drainNATS() }})
	}
	steps = append(steps, drainStep{label: "admin server", stop: a.adminServer.Shutdown})
	return steps
}
