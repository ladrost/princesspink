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
	"net/url"
	"os"
	"os/signal"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/nats-io/nats.go"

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
	target, timeout, err := parseReadinessTarget(args)
	if err != nil {
		return err
	}
	return checkHTTPReadiness(ctx, target, timeout)
}

func parseReadinessTarget(args []string) (string, time.Duration, error) {
	flags := flag.NewFlagSet("healthcheck", flag.ContinueOnError)
	flags.SetOutput(io.Discard)

	adminPort := flags.Int("port", 9090, "Loopback admin port serving /readyz")
	probeTimeout := flags.Duration("timeout", 3*time.Second, "Healthcheck HTTP probe timeout")
	if err := flags.Parse(args); err != nil {
		return "", 0, fmt.Errorf("parse healthcheck flags: %w", err)
	}
	switch {
	case flags.NArg() > 0:
		return "", 0, fmt.Errorf("healthcheck does not accept positional arguments: %v", flags.Args())
	case *adminPort < 1 || *adminPort > 65535:
		return "", 0, fmt.Errorf("invalid healthcheck port %d", *adminPort)
	case *probeTimeout <= 0:
		return "", 0, fmt.Errorf("healthcheck timeout %s must be positive", *probeTimeout)
	}

	u := url.URL{
		Scheme: "http",
		Host:   net.JoinHostPort("127.0.0.1", strconv.Itoa(*adminPort)),
		Path:   "/readyz",
	}
	return u.String(), *probeTimeout, nil
}

func checkHTTPReadiness(ctx context.Context, target string, timeout time.Duration) error {
	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, target, http.NoBody)
	if err != nil {
		return fmt.Errorf("create readiness request: %w", err)
	}

	client := http.Client{Timeout: timeout}
	defer client.CloseIdleConnections()

	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("probe readiness endpoint %s: %w", target, err)
	}
	body, readErr := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if closeErr := resp.Body.Close(); closeErr != nil {
		return errors.Join(readErr, fmt.Errorf("close readiness response: %w", closeErr))
	}
	if readErr != nil {
		return fmt.Errorf("read readiness response: %w", readErr)
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("readiness endpoint %s returned %d: %s", target, resp.StatusCode, strings.TrimSpace(string(body)))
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

	report, err := migrateChatSchema(ctx, cfg, buildInfo)
	if err != nil {
		return err
	}

	_, err = fmt.Fprintf(stdout, "chat-world-registry migrate completed applied=%d active_key_version=%d pg_version=%d\n",
		len(report.AppliedVersions), report.ActiveSchemaKey.KeyVersion, report.Baseline.ServerVersionNum)
	return err
}

func migrateChatSchema(ctx context.Context, cfg svccfg.MigrateConfig, buildInfo sharedcfg.BuildInfo) (repository.MigrationReport, error) {
	var report repository.MigrationReport
	err := withCommandPool(
		ctx,
		cfg.Log,
		cfg.Service,
		buildInfo,
		cfg.Postgres,
		cfg.Encryption,
		func(runCtx context.Context, pool *pgxpool.Pool, logger *slog.Logger) error {
			var migErr error
			report, migErr = repository.Migrate(runCtx, pool, cfg.Encryption, logger)
			if migErr != nil {
				return fmt.Errorf("migrate chat schema: %w", migErr)
			}
			return nil
		},
	)
	return report, err
}

func runBootstrap(ctx context.Context, args []string, stdout io.Writer, buildInfo sharedcfg.BuildInfo) error {
	if len(args) > 0 {
		return fmt.Errorf("bootstrap subcommand does not accept positional flags or arguments")
	}

	cfg, err := svccfg.LoadBootstrap(ctx)
	if err != nil {
		return fmt.Errorf("load bootstrap configuration: %w", err)
	}

	encPolicy := sharedcfg.EncryptionConfig{
		TLSRequirePQ:          cfg.TLSRequirePQ,
		TLSAllowPureMLKEM1024: cfg.TLSAllowPureMLKEM1024,
	}
	var report service.BootstrapReport
	if runErr := withCommandPool(
		ctx,
		cfg.Log,
		cfg.Service,
		buildInfo,
		cfg.Postgres,
		encPolicy,
		func(runCtx context.Context, pool *pgxpool.Pool, logger *slog.Logger) error {
			if _, baseErr := repository.VerifyPostgresBaseline(runCtx, pool); baseErr != nil {
				return fmt.Errorf("verify postgresql 19+ baseline: %w", baseErr)
			}
			worldRepo, repoErr := repository.NewWorldServerRepository(pool, nil)
			if repoErr != nil {
				return fmt.Errorf("initialize world server repository: %w", repoErr)
			}
			var bootErr error
			report, bootErr = service.Bootstrap(runCtx, worldRepo, logger)
			if bootErr != nil {
				return fmt.Errorf("bootstrap starter world servers: %w", bootErr)
			}
			return nil
		},
	); runErr != nil {
		return runErr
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

func withCommandPool(
	ctx context.Context,
	logCfg sharedcfg.LogConfig,
	svcInfo sharedcfg.ServiceInfo,
	buildInfo sharedcfg.BuildInfo,
	pgCfg sharedcfg.PostgresConfig,
	encCfg sharedcfg.EncryptionConfig,
	fn func(context.Context, *pgxpool.Pool, *slog.Logger) error,
) error {
	logger, err := newCommandLogger(logCfg, svcInfo, buildInfo)
	if err != nil {
		return err
	}
	pool, err := repository.NewPool(ctx, pgCfg, svcInfo.Environment, encCfg)
	if err != nil {
		return fmt.Errorf("connect postgresql 19+: %w", err)
	}
	defer pool.Close()
	return fn(ctx, pool, logger)
}

func runServe(ctx context.Context, args []string, buildInfo sharedcfg.BuildInfo) error {
	if len(args) > 0 {
		return fmt.Errorf("serve subcommand does not accept positional arguments")
	}

	cfg, err := svccfg.Load(ctx)
	if err != nil {
		return fmt.Errorf("load runtime configuration: %w", err)
	}

	app, closers, err := assembleRegistryApp(ctx, cfg, buildInfo)
	if err != nil {
		return err
	}
	defer closers.closeAll()

	return app.run(ctx)
}

type closerStack struct {
	fns []func()
}

func (c *closerStack) add(fn func()) {
	if fn != nil {
		c.fns = append(c.fns, fn)
	}
}

func (c *closerStack) closeAll() {
	for _, fn := range slices.Backward(c.fns) {
		fn()
	}
}

func setupObservability(
	ctx context.Context,
	cfg svccfg.Config,
	buildInfo sharedcfg.BuildInfo,
	closers *closerStack,
) (*slog.Logger, *telemetry.Runtime, error) {
	logger, err := newCommandLogger(cfg.Log, cfg.Service, buildInfo)
	if err != nil {
		return nil, nil, err
	}

	telCfg := telemetry.Config{
		Service:   cfg.Service,
		Telemetry: cfg.Telemetry,
		Server:    cfg.Server,
	}
	rt, err := telemetry.Init(ctx, telCfg, buildInfo, telemetry.WithLogger(logger))
	if err != nil {
		return nil, nil, fmt.Errorf("initialize telemetry: %w", err)
	}

	closers.add(func() {
		drainCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if shutErr := rt.Shutdown(drainCtx); shutErr != nil {
			logger.ErrorContext(drainCtx, "telemetry shutdown failed", slog.String("error", shutErr.Error()))
		}
	})
	return logger, rt, nil
}

func openEncryptedDataPlane(
	ctx context.Context,
	pgCfg sharedcfg.PostgresConfig,
	env sharedcfg.Environment,
	encCfg sharedcfg.EncryptionConfig,
	closers *closerStack,
) (*pgxpool.Pool, *sharedcrypto.KeyRing, *repository.OutboxStore, *repository.WorldServerRepository, error) {
	pool, err := repository.NewPool(ctx, pgCfg, env, encCfg)
	if err != nil {
		return nil, nil, nil, nil, fmt.Errorf("connect postgresql 19+: %w", err)
	}
	closers.add(pool.Close)

	if _, baseErr := repository.VerifyPostgresBaseline(ctx, pool); baseErr != nil {
		return nil, nil, nil, nil, fmt.Errorf("verify postgresql 19+ baseline: %w", baseErr)
	}

	kek, err := repository.DeriveKEK(encCfg)
	if err != nil {
		return nil, nil, nil, nil, fmt.Errorf("derive CHAT_KEK_FILE: %w", err)
	}

	keyRing, err := repository.LoadKeyRing(ctx, pool, kek)
	if err != nil {
		return nil, nil, nil, nil, fmt.Errorf("load chat encryption keyring: %w", err)
	}
	closers.add(keyRing.Zeroize)

	outboxStore, err := repository.NewOutboxStore(pool, keyRing)
	if err != nil {
		return nil, nil, nil, nil, fmt.Errorf("initialize outbox store: %w", err)
	}
	worldRepo, err := repository.NewWorldServerRepository(pool, outboxStore)
	if err != nil {
		return nil, nil, nil, nil, fmt.Errorf("initialize world server repository: %w", err)
	}
	return pool, keyRing, outboxStore, worldRepo, nil
}

func startOutboxInfrastructure(
	ctx context.Context,
	cfg svccfg.Config,
	outboxStore *repository.OutboxStore,
	logger *slog.Logger,
	rt *telemetry.Runtime,
	closers *closerStack,
) (*nats.Conn, *outbox.Relay, error) {
	nc, js, err := outbox.ConnectNATS(cfg.Service.Environment, cfg.NATS, cfg.Encryption, logger)
	if err != nil {
		return nil, nil, fmt.Errorf("connect nats jetstream: %w", err)
	}
	closers.add(nc.Close)

	replicas := 1
	if cfg.Service.Environment == sharedcfg.EnvironmentStaging || cfg.Service.Environment == sharedcfg.EnvironmentProd {
		replicas = 3
	}
	if _, streamErr := outbox.EnsureChatWorldStream(ctx, js, cfg.Outbox.StreamName, replicas); streamErr != nil {
		return nil, nil, fmt.Errorf("ensure chat_world jetstream stream: %w", streamErr)
	}

	pub, err := outbox.NewJetStreamPublisher(js, rt)
	if err != nil {
		return nil, nil, fmt.Errorf("initialize jetstream publisher: %w", err)
	}
	relay, err := outbox.NewRelay(outboxStore, pub, cfg.Outbox, logger, rt)
	if err != nil {
		return nil, nil, fmt.Errorf("initialize outbox relay: %w", err)
	}
	return nc, relay, nil
}

func openUserAdminAuthorizer(
	ctx context.Context,
	cfg svccfg.Config,
	serviceVersion string,
	rt *telemetry.Runtime,
	logger *slog.Logger,
	closers *closerStack,
) (service.Authorizer, error) {
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}
	target := strings.TrimSpace(cfg.Upstreams.UserAdminTarget)
	if target == "" {
		logger.WarnContext(ctx, "USER_ADMIN_GRPC_TARGET unset in local mode; authenticated SetWorldServerStatus and actor-scoped directory queries will fail closed")
		return unconfiguredAuthorizer{}, nil
	}

	clientTLS := service.BuildClientTLSConfig(cfg.Upstreams, cfg.Server, cfg.Encryption)
	conn, err := service.DialGRPCClient(target, cfg.Service.Environment, serviceVersion, cfg.Upstreams.CallTimeout, clientTLS, rt)
	if err != nil {
		return nil, fmt.Errorf("dial user-admin gRPC target %q: %w", target, err)
	}
	closers.add(func() {
		if closeErr := conn.Close(); closeErr != nil {
			logger.WarnContext(context.Background(), "failed to close user-admin gRPC connection", slog.String("error", closeErr.Error()))
		}
	})

	authz, err := service.NewUserAdminAuthorizer(useradminv1.NewAuthorizationServiceClient(conn))
	if err != nil {
		return nil, err
	}
	return authz, nil
}

func assembleRegistryApp(ctx context.Context, cfg svccfg.Config, buildInfo sharedcfg.BuildInfo) (*registryApp, *closerStack, error) {
	closers := &closerStack{}
	success := false
	defer func() {
		if !success {
			closers.closeAll()
		}
	}()

	logger, rt, err := setupObservability(ctx, cfg, buildInfo, closers)
	if err != nil {
		return nil, nil, err
	}

	pool, keyRing, outboxStore, worldRepo, err := openEncryptedDataPlane(ctx, cfg.Postgres, cfg.Service.Environment, cfg.Encryption, closers)
	if err != nil {
		return nil, nil, err
	}

	nc, relay, err := startOutboxInfrastructure(ctx, cfg, outboxStore, logger, rt, closers)
	if err != nil {
		return nil, nil, err
	}

	if probeErr := registerReadinessChecks(rt, pool, nc, keyRing); probeErr != nil {
		return nil, nil, fmt.Errorf("register readiness checks: %w", probeErr)
	}

	authz, err := openUserAdminAuthorizer(ctx, cfg, buildInfo.Version, rt, logger, closers)
	if err != nil {
		return nil, nil, err
	}

	registrySvc, err := service.NewRegistryService(
		worldRepo,
		authz,
		buildInfo.Version,
		logger,
		rt,
		service.WithOutboxNotifier(relay.Notify),
		service.WithRequireAdminMFA(cfg.Upstreams.AdminMFARequired()),
	)
	if err != nil {
		return nil, nil, fmt.Errorf("initialize registry service: %w", err)
	}

	adminSrv, err := rt.NewAdminServer(nil)
	if err != nil {
		return nil, nil, fmt.Errorf("create internal admin server: %w", err)
	}
	grpcSrv, err := transport.NewGRPCServer(cfg, buildInfo, registrySvc, logger, rt)
	if err != nil {
		return nil, nil, fmt.Errorf("create grpc server: %w", err)
	}

	success = true
	return &registryApp{
		runtime:          rt,
		adminServer:      adminSrv,
		grpcServer:       grpcSrv,
		outboxRelay:      relay,
		drainNATS:        nc.Drain,
		logger:           logger,
		outboxStreamName: cfg.Outbox.StreamName,
		shutdownTimeout:  cfg.Server.ShutdownTimeout,
	}, closers, nil
}

func registerReadinessChecks(
	rt *telemetry.Runtime,
	pool *pgxpool.Pool,
	nc interface{ IsConnected() bool },
	keyRing *sharedcrypto.KeyRing,
) error {
	checks := []struct {
		name string
		fn   func(context.Context) error
	}{
		{
			name: "postgres",
			fn: func(checkCtx context.Context) error {
				if pool == nil {
					return errors.New("postgres pool is nil")
				}
				return pool.Ping(checkCtx)
			},
		},
		{
			name: "nats",
			fn: func(_ context.Context) error {
				if !nc.IsConnected() {
					return errors.New("nats connection is not connected")
				}
				return nil
			},
		},
		{
			name: "encryption_keyring",
			fn: func(_ context.Context) error {
				if _, ok := keyRing.ActiveVersion(); !ok {
					return errors.New("no active chat encryption key loaded")
				}
				return nil
			},
		},
	}
	for _, c := range checks {
		if err := rt.Probes().RegisterReadinessCheck(c.name, c.fn); err != nil {
			return err
		}
	}
	return nil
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

func (a *registryApp) run(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	logger := a.logger
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}

	adminLn, err := openTCPListener(ctx, "internal admin server", a.adminServer.Addr())
	if err != nil {
		return err
	}
	grpcLn, err := openTCPListener(ctx, "grpc server", a.grpcServer.Addr())
	if err != nil {
		return errors.Join(err, adminLn.Close())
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

	var triggerErr error
	select {
	case <-ctx.Done():
		logger.InfoContext(context.Background(), "shutdown signal received; beginning graceful drain")
	case triggerErr = <-errCh:
	}

	return a.gracefulDrain(triggerErr, &wg, errCh)
}

func openTCPListener(ctx context.Context, label, addr string) (net.Listener, error) {
	var lc net.ListenConfig
	ln, err := lc.Listen(ctx, "tcp", addr)
	if err != nil {
		return nil, fmt.Errorf("listen %s %s: %w", label, addr, err)
	}
	return ln, nil
}

func (a *registryApp) gracefulDrain(triggerErr error, wg *sync.WaitGroup, errCh chan error) error {
	if a.runtime != nil {
		a.runtime.MarkNotReady()
	}
	a.grpcServer.MarkNotServing()

	budget := a.shutdownTimeout
	if budget <= 0 {
		budget = 30 * time.Second
	}
	drainCtx, cancel := context.WithTimeout(context.Background(), budget)
	defer cancel()

	var errs []error
	errs = append(errs, triggerErr)

	stopSteps := []struct {
		name string
		fn   func(context.Context) error
	}{
		{name: "grpc server", fn: a.grpcServer.Shutdown},
	}
	if a.outboxRelay != nil {
		stopSteps = append(stopSteps, struct {
			name string
			fn   func(context.Context) error
		}{name: "outbox relay", fn: a.outboxRelay.Shutdown})
	}
	if a.drainNATS != nil {
		stopSteps = append(stopSteps, struct {
			name string
			fn   func(context.Context) error
		}{name: "nats", fn: func(_ context.Context) error { return a.drainNATS() }})
	}
	stopSteps = append(stopSteps, struct {
		name string
		fn   func(context.Context) error
	}{name: "admin server", fn: a.adminServer.Shutdown})

	for _, step := range stopSteps {
		if stepErr := step.fn(drainCtx); stepErr != nil {
			errs = append(errs, fmt.Errorf("%s shutdown: %w", step.name, stepErr))
		}
	}

	wg.Wait()
	close(errCh)
	for serveErr := range errCh {
		errs = append(errs, serveErr)
	}
	return errors.Join(errs...)
}
