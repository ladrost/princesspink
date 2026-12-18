// SPDX-License-Identifier: BSD-3-Clause

// Command chat-world-registry runs PrincessPink's Eco Modus Tier 3 World Chat
// Server directory, occupancy band tracker, preference-aware recommendation
// service, and canonical chat.* PostgreSQL 19+ migration/bootstrap commands
// (ADR-0001, ADR-0002, ADR-0012, ADR-0014, ADR-0016, ADR-0017, ADR-0018,
// ADR-0024).
//
// Subcommands:
//
//   - serve: starts the internal Post-Quantum Hybrid mTLS gRPC server,
//     internal /healthz /readyz /metrics admin server, and transactional
//     outbox relay onto NATS JetStream stream CHAT_WORLD.
//   - migrate: verifies PostgreSQL 19+ baseline requirements, applies embedded
//     forward-only chat.* SQL migrations idempotently under chat_migrator, and
//     initializes chat.encryption_keys from CHAT_KEK_FILE.
//   - bootstrap: idempotently seeds the 5 starter World Chat Servers
//     (world-global-1 .. world-rp-3) and matching GLOBAL chat.channels rows
//     using ON CONFLICT DO NOTHING.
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
	useradminv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/useradmin/v1"
	"github.com/ladrost/princesspink/libs/telemetry"
	"github.com/ladrost/princesspink/libs/uuid"
	svccfg "github.com/ladrost/princesspink/services/chat-world-registry/internal/config"
	"github.com/ladrost/princesspink/services/chat-world-registry/internal/domain"
	"github.com/ladrost/princesspink/services/chat-world-registry/internal/outbox"
	"github.com/ladrost/princesspink/services/chat-world-registry/internal/repository"
	"github.com/ladrost/princesspink/services/chat-world-registry/internal/service"
	"github.com/ladrost/princesspink/services/chat-world-registry/internal/transport"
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
		if _, writeErr := fmt.Fprintf(os.Stderr, "chat-world-registry: %v\n", err); writeErr != nil {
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
		_, err := fmt.Fprintf(stdout, "chat-world-registry version=%s commit=%s build_date=%s\n",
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

	_, err = fmt.Fprintf(stdout, "chat-world-registry migrate completed applied=%d active_key_version=%d pg_version=%d\n",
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
		return repository.MigrationReport{}, fmt.Errorf("migrate chat schema: %w", err)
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

	encPolicy := sharedcfg.EncryptionConfig{
		TLSRequirePQ:          cfg.TLSRequirePQ,
		TLSAllowPureMLKEM1024: cfg.TLSAllowPureMLKEM1024,
	}
	pool, err := repository.NewPool(ctx, cfg.Postgres, cfg.Service.Environment, encPolicy)
	if err != nil {
		return fmt.Errorf("connect postgresql 19+: %w", err)
	}
	defer pool.Close()

	if _, baseErr := repository.VerifyPostgresBaseline(ctx, pool); baseErr != nil {
		return fmt.Errorf("verify postgresql 19+ baseline: %w", baseErr)
	}

	worldRepo, err := repository.NewWorldServerRepository(pool, nil)
	if err != nil {
		return fmt.Errorf("initialize world server repository: %w", err)
	}

	report, err := service.Bootstrap(ctx, worldRepo, logger)
	if err != nil {
		return fmt.Errorf("bootstrap starter world servers: %w", err)
	}

	createdCount := 0
	for _, srv := range report.Servers {
		if srv.Created {
			createdCount++
		}
	}
	_, err = fmt.Fprintf(stdout, "chat-world-registry bootstrap completed seeded_servers=%d newly_created=%d\n",
		len(report.Servers), createdCount)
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

	app, cleanup, err := buildRegistryApp(ctx, cfg, buildInfo)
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
	worldRepo *repository.WorldServerRepository
	nc        *nats.Conn
	js        jetstream.JetStream
	relay     *outbox.Relay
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
	worldRepo, err := repository.NewWorldServerRepository(pool, outboxStore)
	if err != nil {
		return outboxStack{}, fmt.Errorf("initialize world server repository: %w", err)
	}

	nc, js, err := outbox.ConnectNATS(cfg.Service.Environment, cfg.NATS, cfg.Encryption, logger)
	if err != nil {
		return outboxStack{}, fmt.Errorf("connect nats jetstream: %w", err)
	}
	streamReplicas := 1
	if cfg.Service.Environment == sharedcfg.EnvironmentStaging || cfg.Service.Environment == sharedcfg.EnvironmentProd {
		streamReplicas = 3
	}
	if _, streamErr := outbox.EnsureChatWorldStream(ctx, js, cfg.Outbox.StreamName, streamReplicas); streamErr != nil {
		nc.Close()
		return outboxStack{}, fmt.Errorf("ensure chat_world jetstream stream: %w", streamErr)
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
		worldRepo: worldRepo,
		nc:        nc,
		js:        js,
		relay:     relay,
	}, nil
}

type upstreamWiring struct {
	authorizer service.Authorizer
	closeConns func()
}

func wireUpstreamClients(
	ctx context.Context,
	cfg svccfg.Config,
	serviceVersion string,
	rt *telemetry.Runtime,
	logger *slog.Logger,
) (upstreamWiring, error) {
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}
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
		wiring.authorizer = authzClient
	} else {
		logger.WarnContext(ctx, "USER_ADMIN_GRPC_TARGET unset in local mode; authenticated SetWorldServerStatus and actor-scoped directory queries will fail closed")
	}

	return wiring, nil
}

func buildRegistryApp(ctx context.Context, cfg svccfg.Config, buildInfo sharedcfg.BuildInfo) (*registryApp, func(), error) {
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

	if probeErr := registerReadinessChecks(rt, pool, stack.nc, keyRing); probeErr != nil {
		runCleanups()
		return nil, nil, fmt.Errorf("register readiness checks: %w", probeErr)
	}

	upstreams, err := wireUpstreamClients(ctx, cfg, buildInfo.Version, rt, logger)
	if err != nil {
		runCleanups()
		return nil, nil, err
	}
	cleanups = append(cleanups, upstreams.closeConns)

	registrySvc, err := service.NewRegistryService(
		stack.worldRepo,
		upstreams.authorizer,
		buildInfo.Version,
		logger,
		rt,
		service.WithOutboxNotifier(stack.relay.Notify),
		service.WithRequireAdminMFA(cfg.Upstreams.AdminMFARequired()),
	)
	if err != nil {
		runCleanups()
		return nil, nil, fmt.Errorf("initialize registry service: %w", err)
	}

	adminSrv, err := rt.NewAdminServer(nil)
	if err != nil {
		runCleanups()
		return nil, nil, fmt.Errorf("create internal admin server: %w", err)
	}
	grpcSrv, err := transport.NewGRPCServer(cfg, buildInfo, registrySvc, logger, rt)
	if err != nil {
		runCleanups()
		return nil, nil, fmt.Errorf("create grpc server: %w", err)
	}

	app := &registryApp{
		runtime:          rt,
		adminServer:      adminSrv,
		grpcServer:       grpcSrv,
		outboxRelay:      stack.relay,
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
		return nil, nil, fmt.Errorf("derive CHAT_KEK_FILE: %w", err)
	}

	keyRing, err := repository.LoadKeyRing(ctx, pool, kek)
	if err != nil {
		return nil, nil, fmt.Errorf("load chat encryption keyring: %w", err)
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
		if pool == nil {
			return errors.New("postgres pool is nil")
		}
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
			return errors.New("no active chat encryption key loaded")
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

type registryApp struct {
	runtime          *telemetry.Runtime
	adminServer      serveRuntimeServer
	grpcServer       serveGRPCServer
	outboxRelay      lifecycleWorker
	drainNATS        func() error
	logger           *slog.Logger
	outboxStreamName string
	shutdownTimeout  time.Duration
}

type drainStep struct {
	label string
	stop  func(context.Context) error
}

func (a *registryApp) run(ctx context.Context) error {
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

	if a.outboxRelay != nil {
		if startErr := a.outboxRelay.Start(ctx); startErr != nil {
			return errors.Join(fmt.Errorf("start outbox relay: %w", startErr), grpcLn.Close(), adminLn.Close())
		}
	}

	errCh := make(chan error, 2)
	var wg sync.WaitGroup
	wg.Go(func() { errCh <- a.adminServer.Serve(adminLn) })
	wg.Go(func() { errCh <- a.grpcServer.Serve(grpcLn) })

	logger.InfoContext(ctx, "chat-world-registry serving",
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

func waitForServeTermination(ctx context.Context, errCh <-chan error, logger *slog.Logger) error {
	select {
	case <-ctx.Done():
		logger.InfoContext(context.Background(), "shutdown signal received; beginning graceful drain")
		return nil
	case err := <-errCh:
		return err
	}
}

func (a *registryApp) drainAndCollectErrors(serveErr error, wg *sync.WaitGroup, errCh chan error) error {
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

func (a *registryApp) shutdownSequence() []drainStep {
	steps := []drainStep{
		{label: "grpc server", stop: a.grpcServer.Shutdown},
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
