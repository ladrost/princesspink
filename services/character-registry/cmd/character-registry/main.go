// SPDX-License-Identifier: BSD-3-Clause

// Command character-registry runs PrincessPink's Eco Modus Tier 2B Canonical
// Character Registry, Encrypted PostgreSQL 19+ Persistence & Temporal Replay
// microservice (ADR-0001, ADR-0012, ADR-0014, ADR-0017, ADR-0018, ADR-0020,
// ADR-0021, ADR-0024).
//
// Subcommands:
//
//   - serve: verifies signed read-only reference SQLite datasets, opens the
//     PostgreSQL 19+ pool and schema keyring, starts the SIMULATION_LIFECYCLE
//     outbox relay, and serves internal PQ Hybrid mTLS gRPC & /healthz /readyz
//     /metrics probes.
//   - migrate: verifies PostgreSQL 19+ baseline requirements, validates both
//     CHARACTER_REGISTRY_KEK_FILE and SQLITE_GAMETES_KEK_FILE, applies embedded
//     30-table character_registry.* migrations, and initializes
//     character_registry.encryption_keys.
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

	sharedcfg "github.com/ladrost/princesspink/libs/config"
	sharedcrypto "github.com/ladrost/princesspink/libs/crypto"
	"github.com/ladrost/princesspink/libs/logging"
	chatv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/chat/v1"
	useradminv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/useradmin/v1"
	"github.com/ladrost/princesspink/libs/telemetry"
	svccfg "github.com/ladrost/princesspink/services/character-registry/internal/config"
	"github.com/ladrost/princesspink/services/character-registry/internal/outbox"
	"github.com/ladrost/princesspink/services/character-registry/internal/refdata"
	"github.com/ladrost/princesspink/services/character-registry/internal/repository"
	"github.com/ladrost/princesspink/services/character-registry/internal/service"
	"github.com/ladrost/princesspink/services/character-registry/internal/transport"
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
		if _, writeErr := fmt.Fprintf(os.Stderr, "character-registry: %v\n", err); writeErr != nil {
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
		_, err := fmt.Fprintf(stdout, "character-registry version=%s commit=%s build_date=%s\n",
			buildInfo.Version, buildInfo.Commit, buildInfo.BuildDate)
		return err
	case "migrate":
		return runMigrate(ctx, subArgs, stdout, buildInfo)
	case "healthcheck":
		return runHealthcheck(ctx, subArgs)
	case "serve":
		return runServe(ctx, subArgs, buildInfo)
	default:
		return fmt.Errorf("unknown subcommand %q (expected one of: serve, migrate, healthcheck, version)", subcmd)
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
	port := fs.Int("port", 9090, "admin HTTP port exposing /readyz")
	timeout := fs.Duration("timeout", 3*time.Second, "healthcheck HTTP request timeout")
	if err := fs.Parse(args); err != nil {
		return "", 0, fmt.Errorf("parse healthcheck flags: %w", err)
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
	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, endpointURL, http.NoBody)
	if err != nil {
		return fmt.Errorf("build healthcheck request: %w", err)
	}
	client := http.Client{Timeout: timeout}
	defer client.CloseIdleConnections()

	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("probe %s: %w", endpointURL, err)
	}
	snippet, readErr := readHealthcheckBody(resp.StatusCode, resp.Body)
	closeErr := resp.Body.Close()
	if err := errors.Join(readErr, closeErr); err != nil {
		return fmt.Errorf("consume healthcheck response %s: %w", endpointURL, err)
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("healthcheck %s returned status %d (%s)", endpointURL, resp.StatusCode, snippet)
	}
	return nil
}

func readHealthcheckBody(statusCode int, body io.Reader) (string, error) {
	limited := io.LimitReader(body, 4096)
	if statusCode == http.StatusOK {
		_, err := io.Copy(io.Discard, limited)
		return "", err
	}
	raw, err := io.ReadAll(limited)
	return strings.TrimSpace(string(raw)), err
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

	logger, err := newCommandLogger(cfg.Log, cfg.Service, buildInfo)
	if err != nil {
		return err
	}

	if cfg.RefData.Configured() && cfg.RefData.ShouldVerifyOnStartup() {
		manifestPath, desirePath, mammaryPath := cfg.RefData.ResolvedPaths()
		if _, refErr := refdata.LoadAndVerify(ctx, manifestPath, desirePath, mammaryPath); refErr != nil {
			return fmt.Errorf("verify signed SQLite reference datasets: %w", refErr)
		}
	}

	pool, err := repository.NewPool(ctx, cfg.Postgres, cfg.Service.Environment, cfg.Encryption)
	if err != nil {
		return fmt.Errorf("connect postgresql 19+: %w", err)
	}
	defer pool.Close()

	report, err := repository.Migrate(ctx, pool, cfg.Encryption, cfg.GametesEncryption, logger)
	if err != nil {
		return fmt.Errorf("migrate character_registry schema: %w", err)
	}

	_, err = fmt.Fprintf(stdout, "character-registry migrate completed applied=%d active_key_version=%d pg_version=%d\n",
		len(report.AppliedVersions), report.ActiveSchemaKey.KeyVersion, report.Baseline.ServerVersionNum)
	return err
}

func runServe(ctx context.Context, args []string, buildInfo sharedcfg.BuildInfo) error {
	if len(args) > 0 {
		return fmt.Errorf("serve subcommand does not accept positional flags or arguments")
	}

	cfg, err := svccfg.Load(ctx)
	if err != nil {
		return fmt.Errorf("load serve configuration: %w", err)
	}

	app, cleanup, err := buildServeApp(ctx, cfg, buildInfo)
	if err != nil {
		return err
	}
	defer cleanup()

	return app.run(ctx)
}

func buildServeApp(
	ctx context.Context,
	cfg svccfg.Config,
	buildInfo sharedcfg.BuildInfo,
) (*registryApp, func(), error) {
	logger, err := newCommandLogger(cfg.Log, cfg.Service, buildInfo)
	if err != nil {
		return nil, nil, err
	}

	var cleanups []func()
	runCleanups := func() {
		for _, fn := range slices.Backward(cleanups) {
			fn()
		}
	}

	var loadedRefData *refdata.LoadedDatasets
	if cfg.RefData.Configured() && cfg.RefData.ShouldVerifyOnStartup() {
		manifestPath, desirePath, mammaryPath := cfg.RefData.ResolvedPaths()
		loadedRefData, err = refdata.LoadAndVerify(ctx, manifestPath, desirePath, mammaryPath)
		if err != nil {
			return nil, nil, fmt.Errorf("verify signed SQLite reference datasets: %w", err)
		}
		logger.InfoContext(ctx, "verified signed read-only SQLite reference datasets",
			slog.String("desire_version", loadedRefData.DesireVersion),
			slog.String("mammary_version", loadedRefData.MammaryVersion),
		)
	}

	pool, keyRing, gametesKEK, err := openPoolAndKeys(ctx, cfg)
	if err != nil {
		return nil, nil, err
	}
	cleanups = append(cleanups,
		pool.Close,
		keyRing.Zeroize,
	)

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
		runCleanups()
		return nil, nil, fmt.Errorf("initialize OpenTelemetry runtime: %w", err)
	}
	cleanups = append(cleanups, func() {
		shutCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if shutErr := rt.Shutdown(shutCtx); shutErr != nil {
			logger.WarnContext(shutCtx, "telemetry shutdown failed", slog.String("error", shutErr.Error()))
		}
	})

	repo, err := repository.NewRegistryRepo(pool, keyRing, gametesKEK)
	if err != nil {
		runCleanups()
		return nil, nil, fmt.Errorf("initialize registry repository: %w", err)
	}

	var (
		relay              *outbox.Relay
		gdprConsumer       *service.GDPRErasureConsumer
		governanceConsumer *service.GovernanceEventConsumer
		transferSweeper    *service.TransferExpirySweeper
		nc                 *nats.Conn
		js                 jetstream.JetStream
		drainNATS          func() error
	)
	if strings.TrimSpace(cfg.NATS.URL) != "" {
		outboxStore, storeErr := repository.NewOutboxStore(pool, keyRing)
		if storeErr != nil {
			runCleanups()
			return nil, nil, storeErr
		}
		var jsConnErr error
		nc, js, jsConnErr = outbox.ConnectNATS(cfg.Service.Environment, cfg.NATS, cfg.Encryption, logger)
		if jsConnErr != nil {
			runCleanups()
			return nil, nil, jsConnErr
		}
		cleanups = append(cleanups, nc.Close)
		drainNATS = nc.Drain

		replicas := 1
		if cfg.Service.Environment == sharedcfg.EnvironmentStaging || cfg.Service.Environment == sharedcfg.EnvironmentProd {
			replicas = 3
		}
		if _, streamErr := outbox.EnsureSimulationLifecycleStream(ctx, js, cfg.Outbox.StreamName, replicas); streamErr != nil {
			runCleanups()
			return nil, nil, streamErr
		}
		pub, pubErr := outbox.NewJetStreamPublisher(js, rt)
		if pubErr != nil {
			runCleanups()
			return nil, nil, pubErr
		}
		relay, err = outbox.NewRelay(outboxStore, pub, cfg.Outbox, logger, rt)
		if err != nil {
			runCleanups()
			return nil, nil, err
		}
	}

	authzClient, groupClient, groupSeatClient, chatBlockChecker, gdprAckClient, err := openUpstreamClients(ctx, cfg, buildInfo.Version, rt, logger, &cleanups)
	if err != nil {
		runCleanups()
		return nil, nil, err
	}

	var notifier service.OutboxNotifier
	if relay != nil {
		notifier = relay
	}
	regSvc, err := service.NewRegistryService(
		repo,
		loadedRefData,
		notifier,
		buildInfo.Version,
		service.WithAuthorizer(authzClient),
		service.WithGroupPolicyClient(groupClient),
		service.WithGroupSeatClient(groupSeatClient),
		service.WithChatBlockChecker(chatBlockChecker),
		service.WithTransferPolicy(cfg.TransferPolicy.MaxPendingRequestsPerUser, cfg.TransferPolicy.PostDeclineCooldown),
		service.WithRequireGMMFA(cfg.Upstreams.RequireGMMFABool()),
	)
	if err != nil {
		runCleanups()
		return nil, nil, fmt.Errorf("initialize registry service: %w", err)
	}

	if js != nil && cfg.GDPRConsumer.IsEnabled() {
		gdprConsumer, err = service.NewGDPRErasureConsumer(
			js, repo, gdprAckClient, notifier, cfg.GDPRConsumer, buildInfo.Version, logger, rt,
		)
		if err != nil {
			runCleanups()
			return nil, nil, fmt.Errorf("initialize gdpr erasure consumer: %w", err)
		}
	}

	if js != nil && cfg.GovernanceConsumer.IsEnabled() {
		governanceConsumer, err = service.NewGovernanceEventConsumer(
			js, repo, notifier, cfg.GovernanceConsumer, buildInfo.Version, logger, rt,
		)
		if err != nil {
			runCleanups()
			return nil, nil, fmt.Errorf("initialize governance consumer: %w", err)
		}
	}

	if cfg.TransferPolicy.IsSweeperEnabled() {
		transferSweeper, err = service.NewTransferExpirySweeper(
			repo, notifier, cfg.TransferPolicy, buildInfo.Version, logger,
		)
		if err != nil {
			runCleanups()
			return nil, nil, fmt.Errorf("initialize transfer expiry sweeper: %w", err)
		}
	}

	if readyErr := registerReadinessChecks(rt, pool, nc, keyRing); readyErr != nil {
		runCleanups()
		return nil, nil, fmt.Errorf("register readiness checks: %w", readyErr)
	}

	adminSrv, err := rt.NewAdminServer()
	if err != nil {
		runCleanups()
		return nil, nil, fmt.Errorf("create internal admin server: %w", err)
	}
	grpcSrv, err := transport.NewGRPCServer(cfg, buildInfo, regSvc, logger, rt)
	if err != nil {
		runCleanups()
		return nil, nil, fmt.Errorf("create grpc server: %w", err)
	}

	app := &registryApp{
		runtime:            rt,
		adminServer:        adminSrv,
		grpcServer:         grpcSrv,
		outboxRelay:        relay,
		gdprConsumer:       gdprConsumer,
		governanceConsumer: governanceConsumer,
		transferSweeper:    transferSweeper,
		drainNATS:          drainNATS,
		logger:             logger,
		shutdownTimeout:    cfg.Server.ShutdownTimeout,
	}
	return app, runCleanups, nil
}

func openUpstreamClients(
	ctx context.Context,
	cfg svccfg.Config,
	serviceVersion string,
	rt *telemetry.Runtime,
	logger *slog.Logger,
	cleanups *[]func(),
) (service.Authorizer, service.GroupPolicyClient, service.GroupSeatClient, service.ChatBlockChecker, service.GdprAckClient, error) {
	clientTLS := service.BuildClientTLSConfig(cfg.Upstreams, cfg.Server, cfg.Encryption)

	var (
		authzClient service.Authorizer        = service.FailClosedAuthorizer{}
		groupClient service.GroupPolicyClient = service.DefaultGroupPolicyClient{}
		groupSeat   service.GroupSeatClient   = service.FailClosedGroupSeatClient{}
		gdprAck     service.GdprAckClient     = service.UnconfiguredGdprAckClient{}
	)
	uaTarget := strings.TrimSpace(cfg.Upstreams.UserAdminTarget)
	if uaTarget == "" {
		logger.WarnContext(ctx, "USER_ADMIN_GRPC_TARGET unset in local mode; synchronous user-admin authorization, Group seat sync, and Art. 19 acks will fail closed")
	} else {
		uaConn, err := service.DialGRPCClient(uaTarget, cfg.Service.Environment, serviceVersion, cfg.Upstreams.CallTimeout, clientTLS, rt)
		if err != nil {
			return nil, nil, nil, nil, nil, fmt.Errorf("dial user-admin gRPC target %q: %w", uaTarget, err)
		}
		*cleanups = append(*cleanups, func() {
			if closeErr := uaConn.Close(); closeErr != nil {
				logger.WarnContext(context.Background(), "failed to close user-admin gRPC connection", slog.String("error", closeErr.Error()))
			}
		})

		authzClient, err = service.NewUserAdminAuthorizer(useradminv1.NewAuthorizationServiceClient(uaConn))
		if err != nil {
			return nil, nil, nil, nil, nil, err
		}
		groupClient, err = service.NewUserAdminGroupClient(useradminv1.NewGroupServiceClient(uaConn))
		if err != nil {
			return nil, nil, nil, nil, nil, err
		}
		if sc, ok := groupClient.(service.GroupSeatClient); ok {
			groupSeat = sc
		}
		gdprAck, err = service.NewUserAdminGdprAckClient(useradminv1.NewGdprServiceClient(uaConn))
		if err != nil {
			return nil, nil, nil, nil, nil, err
		}
	}

	var chatChecker service.ChatBlockChecker = service.FailClosedChatBlockChecker{}
	chatTarget := strings.TrimSpace(cfg.Upstreams.ChatServiceTarget)
	if chatTarget == "" {
		logger.WarnContext(ctx, "CHAT_SERVICE_GRPC_TARGET unset in local mode; transfer REQUEST chat.user_blocks checks will fail closed")
	} else {
		chatTimeout := cfg.Upstreams.ChatCallTimeout
		if chatTimeout <= 0 {
			chatTimeout = cfg.Upstreams.CallTimeout
		}
		chatConn, err := service.DialGRPCClient(chatTarget, cfg.Service.Environment, serviceVersion, chatTimeout, clientTLS, rt)
		if err != nil {
			return nil, nil, nil, nil, nil, fmt.Errorf("dial chat-service gRPC target %q: %w", chatTarget, err)
		}
		*cleanups = append(*cleanups, func() {
			if closeErr := chatConn.Close(); closeErr != nil {
				logger.WarnContext(context.Background(), "failed to close chat-service gRPC connection", slog.String("error", closeErr.Error()))
			}
		})
		chatChecker, err = service.NewChatServiceBlockChecker(chatv1.NewChatServiceClient(chatConn))
		if err != nil {
			return nil, nil, nil, nil, nil, err
		}
	}

	return authzClient, groupClient, groupSeat, chatChecker, gdprAck, nil
}

func openPoolAndKeys(
	ctx context.Context,
	cfg svccfg.Config,
) (*pgxpool.Pool, *sharedcrypto.KeyRing, *sharedcrypto.KEKPrivateKey, error) {
	pool, err := repository.NewPool(ctx, cfg.Postgres, cfg.Service.Environment, cfg.Encryption)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("connect postgresql 19+: %w", err)
	}
	cleanupPool := true
	defer func() {
		if cleanupPool {
			pool.Close()
		}
	}()

	registryKEK, err := repository.DeriveRegistryKEK(cfg.Encryption)
	if err != nil {
		return nil, nil, nil, err
	}

	gametesKEK, err := repository.DeriveGametesKEK(cfg.GametesEncryption)
	if err != nil {
		return nil, nil, nil, err
	}

	keyRing, err := repository.VerifyEncryptionReady(ctx, pool, registryKEK)
	if err != nil {
		return nil, nil, nil, err
	}

	cleanupPool = false
	return pool, keyRing, gametesKEK, nil
}

func registerReadinessChecks(
	rt *telemetry.Runtime,
	pool *pgxpool.Pool,
	nc *nats.Conn,
	keyRing *sharedcrypto.KeyRing,
) error {
	if err := rt.Probes().RegisterReadinessCheck("postgres", func(checkCtx context.Context) error {
		return pool.Ping(checkCtx)
	}); err != nil {
		return err
	}
	if nc != nil {
		if err := rt.Probes().RegisterReadinessCheck("nats", func(_ context.Context) error {
			if !nc.IsConnected() {
				return errors.New("nats connection is not connected")
			}
			return nil
		}); err != nil {
			return err
		}
	}
	return rt.Probes().RegisterReadinessCheck("encryption_keyring", func(_ context.Context) error {
		if _, ok := keyRing.ActiveVersion(); !ok {
			return errors.New("no active character_registry encryption key loaded")
		}
		return nil
	})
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
	runtime            *telemetry.Runtime
	adminServer        serveRuntimeServer
	grpcServer         serveGRPCServer
	outboxRelay        lifecycleWorker
	gdprConsumer       lifecycleWorker
	governanceConsumer lifecycleWorker
	transferSweeper    lifecycleWorker
	drainNATS          func() error
	logger             *slog.Logger
	shutdownTimeout    time.Duration
}

type namedWorker struct {
	label  string
	worker lifecycleWorker
}

func (a *registryApp) namedWorkers() []namedWorker {
	return []namedWorker{
		{label: "outbox relay", worker: a.outboxRelay},
		{label: "gdpr erasure consumer", worker: a.gdprConsumer},
		{label: "governance consumer", worker: a.governanceConsumer},
		{label: "transfer expiry sweeper", worker: a.transferSweeper},
	}
}

func (a *registryApp) openListeners(ctx context.Context) (net.Listener, net.Listener, error) {
	var lc net.ListenConfig
	adminLn, err := lc.Listen(ctx, "tcp", a.adminServer.Addr())
	if err != nil {
		return nil, nil, fmt.Errorf("listen internal admin server %s: %w", a.adminServer.Addr(), err)
	}
	grpcLn, err := lc.Listen(ctx, "tcp", a.grpcServer.Addr())
	if err != nil {
		return nil, nil, errors.Join(fmt.Errorf("listen grpc server %s: %w", a.grpcServer.Addr(), err), adminLn.Close())
	}
	return adminLn, grpcLn, nil
}

func startAppWorkers(ctx context.Context, workers []namedWorker) error {
	for idx, w := range workers {
		if w.worker == nil {
			continue
		}
		if err := w.worker.Start(ctx); err != nil {
			var rollbackErrs []error
			rollbackErrs = append(rollbackErrs, fmt.Errorf("start %s: %w", w.label, err))
			for _, prev := range slices.Backward(workers[:idx]) {
				if prev.worker != nil {
					if stopErr := prev.worker.Shutdown(ctx); stopErr != nil {
						rollbackErrs = append(rollbackErrs, fmt.Errorf("rollback %s: %w", prev.label, stopErr))
					}
				}
			}
			return errors.Join(rollbackErrs...)
		}
	}
	return nil
}

func (a *registryApp) run(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	logger := a.logger
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}

	adminLn, grpcLn, err := a.openListeners(ctx)
	if err != nil {
		return err
	}
	workers := a.namedWorkers()
	if startErr := startAppWorkers(ctx, workers); startErr != nil {
		return errors.Join(startErr, grpcLn.Close(), adminLn.Close())
	}

	errCh := make(chan error, 2)
	var wg sync.WaitGroup
	wg.Go(func() { errCh <- a.adminServer.Serve(adminLn) })
	wg.Go(func() { errCh <- a.grpcServer.Serve(grpcLn) })

	logger.InfoContext(ctx, "character-registry serving",
		slog.String("grpc_addr", grpcLn.Addr().String()),
		slog.String("admin_addr", adminLn.Addr().String()),
	)

	var serveErr error
	select {
	case <-ctx.Done():
		logger.InfoContext(context.Background(), "shutdown signal received; beginning graceful drain")
	case serveErr = <-errCh:
	}

	errs := a.gracefulDrain(serveErr, workers)
	wg.Wait()
	close(errCh)
	for srvErr := range errCh {
		errs = append(errs, srvErr)
	}
	return errors.Join(errs...)
}

func (a *registryApp) gracefulDrain(serveErr error, workers []namedWorker) []error {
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
	if err := a.grpcServer.Shutdown(drainCtx); err != nil {
		errs = append(errs, fmt.Errorf("shutdown grpc server: %w", err))
	}
	for _, w := range slices.Backward(workers) {
		if w.worker == nil {
			continue
		}
		if err := w.worker.Shutdown(drainCtx); err != nil {
			errs = append(errs, fmt.Errorf("shutdown %s: %w", w.label, err))
		}
	}
	if a.drainNATS != nil {
		if err := a.drainNATS(); err != nil {
			errs = append(errs, fmt.Errorf("shutdown nats drain: %w", err))
		}
	}
	if err := a.adminServer.Shutdown(drainCtx); err != nil {
		errs = append(errs, fmt.Errorf("shutdown admin server: %w", err))
	}
	return errs
}
