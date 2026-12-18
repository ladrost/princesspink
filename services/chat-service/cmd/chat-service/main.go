// SPDX-License-Identifier: BSD-3-Clause

// Command chat-service runs PrincessPink's Eco Modus Tier 3 real-time World,
// Group, and 1-to-1 Direct Message chat backend, per-channel HKDF-SHA-384
// AEAD persistence, multi-stream outbox relay (CHAT_WORLD, CHAT_GROUP,
// CHAT_DM), and EU GDPR Art. 15/17/19 handlers (ADR-0001, ADR-0002, ADR-0012,
// ADR-0014, ADR-0017, ADR-0018, ADR-0022, ADR-0024, ADR-0025).
//
// Subcommands:
//
//   - serve: starts the internal Post-Quantum Hybrid mTLS gRPC server,
//     internal /healthz /readyz /metrics admin server, multi-stream outbox
//     relay, and durable USERS_GOVERNANCE GDPR erasure pull consumer.
//   - migrate: verifies PostgreSQL 19+ baseline guardrails, applied chat.*
//     DDL schema readiness, and active CHAT_KEK_FILE DEK unwrapping.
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
	"maps"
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
	"github.com/nats-io/nats.go/jetstream"

	sharedcfg "github.com/ladrost/princesspink/libs/config"
	sharedcrypto "github.com/ladrost/princesspink/libs/crypto"
	"github.com/ladrost/princesspink/libs/logging"
	chatv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/chat/v1"
	useradminv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/useradmin/v1"
	"github.com/ladrost/princesspink/libs/telemetry"
	svccfg "github.com/ladrost/princesspink/services/chat-service/internal/config"
	"github.com/ladrost/princesspink/services/chat-service/internal/outbox"
	"github.com/ladrost/princesspink/services/chat-service/internal/repository"
	"github.com/ladrost/princesspink/services/chat-service/internal/service"
	"github.com/ladrost/princesspink/services/chat-service/internal/transport"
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
		if _, writeErr := fmt.Fprintf(os.Stderr, "chat-service: %v\n", err); writeErr != nil {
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
		_, err := fmt.Fprintf(stdout, "chat-service version=%s commit=%s build_date=%s\n",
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
	target, timeout, err := parseReadinessTarget(args)
	if err != nil {
		return err
	}
	return checkHTTPReadiness(ctx, target, timeout)
}

func parseReadinessTarget(args []string) (string, time.Duration, error) {
	fs := flag.NewFlagSet("healthcheck", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	portFlag := fs.Int("port", 9090, "internal admin port serving /readyz")
	timeoutFlag := fs.Duration("timeout", 3*time.Second, "readiness probe timeout")
	if err := fs.Parse(args); err != nil {
		return "", 0, fmt.Errorf("parse healthcheck flags: %w", err)
	}
	if fs.NArg() > 0 {
		return "", 0, fmt.Errorf("healthcheck accepts no positional arguments")
	}
	if *portFlag < 1 || *portFlag > 65535 {
		return "", 0, fmt.Errorf("invalid healthcheck port %d", *portFlag)
	}
	if *timeoutFlag <= 0 {
		return "", 0, fmt.Errorf("healthcheck timeout must be > 0 (got %s)", *timeoutFlag)
	}
	probeURL := url.URL{
		Scheme: "http",
		Host:   net.JoinHostPort("127.0.0.1", strconv.Itoa(*portFlag)),
		Path:   "/readyz",
	}
	return probeURL.String(), *timeoutFlag, nil
}

func checkHTTPReadiness(ctx context.Context, targetURL string, timeout time.Duration) error {
	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, targetURL, http.NoBody)
	if err != nil {
		return fmt.Errorf("build readiness request: %w", err)
	}

	client := &http.Client{Timeout: timeout}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("readiness probe failed: %w", err)
	}
	defer func() {
		if closeErr := resp.Body.Close(); closeErr != nil {
			_ = closeErr // Benign response body close after status verification.
		}
	}()

	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return fmt.Errorf("readiness probe returned HTTP %d", resp.StatusCode)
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
		return nil, fmt.Errorf("initialize structured logger: %w", err)
	}
	return logger, nil
}

func runMigrate(ctx context.Context, args []string, stdout io.Writer, buildInfo sharedcfg.BuildInfo) error {
	if len(args) > 0 {
		return fmt.Errorf("migrate subcommand does not accept positional arguments")
	}

	cfg, err := svccfg.LoadMigrate(ctx)
	if err != nil {
		return fmt.Errorf("load migrate configuration: %w", err)
	}

	report, err := verifyChatSchema(ctx, cfg, buildInfo)
	if err != nil {
		return err
	}

	_, err = fmt.Fprintf(
		stdout,
		"chat-service migrate readiness ok pg=%d schema_version=%d active_key_v=%d aead=%s\n",
		report.Baseline.ServerVersionNum,
		report.SchemaVersion,
		report.ActiveSchemaKey.KeyVersion,
		report.ActiveSchemaKey.AEADAlg.String(),
	)
	return err
}

func verifyChatSchema(ctx context.Context, cfg svccfg.MigrateConfig, buildInfo sharedcfg.BuildInfo) (repository.ReadinessReport, error) {
	var report repository.ReadinessReport
	if err := withCommandPool(
		ctx,
		cfg.Log,
		cfg.Service,
		buildInfo,
		cfg.Postgres,
		cfg.Encryption,
		func(runCtx context.Context, pool *pgxpool.Pool, logger *slog.Logger) error {
			rep, verErr := repository.VerifyReadiness(runCtx, pool, cfg.Encryption, logger)
			if verErr != nil {
				return fmt.Errorf("verify chat.* schema readiness: %w", verErr)
			}
			report = rep
			return nil
		},
	); err != nil {
		return repository.ReadinessReport{}, err
	}
	return report, nil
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

	app, closers, err := assembleChatApp(ctx, cfg, buildInfo)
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

type chatAppAssembler struct {
	closers     *closerStack
	logger      *slog.Logger
	rt          *telemetry.Runtime
	pool        *pgxpool.Pool
	keyRing     *sharedcrypto.KeyRing
	outboxStore *repository.OutboxStore
	chatRepo    *repository.ChatRepository
	nc          *nats.Conn
	js          jetstream.JetStream
	relay       *outbox.Relay
	clients     upstreamClients
	cfg         svccfg.Config
	buildInfo   sharedcfg.BuildInfo
}

func (b *chatAppAssembler) initTelemetry(ctx context.Context) error {
	logger, err := newCommandLogger(b.cfg.Log, b.cfg.Service, b.buildInfo)
	if err != nil {
		return err
	}
	b.logger = logger

	rt, err := telemetry.Init(
		ctx,
		telemetry.Config{
			Server:    b.cfg.Server,
			Service:   b.cfg.Service,
			Telemetry: b.cfg.Telemetry,
		},
		b.buildInfo,
		telemetry.WithLogger(logger),
	)
	if err != nil {
		return fmt.Errorf("initialize telemetry: %w", err)
	}
	b.rt = rt
	b.closers.add(func() { b.shutdownTelemetry(rt, logger) })
	return nil
}

func (b *chatAppAssembler) shutdownTelemetry(rt *telemetry.Runtime, logger *slog.Logger) {
	drainCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := rt.Shutdown(drainCtx); err != nil {
		logger.ErrorContext(drainCtx, "telemetry shutdown failed", slog.String("error", err.Error()))
	}
}

func (b *chatAppAssembler) initEncryptedRepos(ctx context.Context) error {
	pool, err := repository.NewPool(ctx, b.cfg.Postgres, b.cfg.Service.Environment, b.cfg.Encryption)
	if err != nil {
		return fmt.Errorf("connect postgresql 19+: %w", err)
	}
	b.pool = pool
	b.closers.add(pool.Close)

	rep, err := repository.VerifyReadiness(ctx, pool, b.cfg.Encryption, b.logger)
	if err != nil {
		return fmt.Errorf("verify chat.* schema readiness: %w", err)
	}
	_ = rep

	kek, err := repository.DeriveKEK(b.cfg.Encryption)
	if err != nil {
		return fmt.Errorf("derive CHAT_KEK_FILE: %w", err)
	}
	ring, err := repository.LoadKeyRing(ctx, pool, kek)
	if err != nil {
		return fmt.Errorf("load chat encryption keyring: %w", err)
	}
	b.keyRing = ring
	b.closers.add(ring.Zeroize)

	outboxStore, err := repository.NewOutboxStore(pool, ring)
	if err != nil {
		return fmt.Errorf("initialize outbox store: %w", err)
	}
	chatRepo, err := repository.NewChatRepository(pool, ring, outboxStore)
	if err != nil {
		return fmt.Errorf("initialize chat repository: %w", err)
	}
	b.outboxStore = outboxStore
	b.chatRepo = chatRepo
	return nil
}

func (b *chatAppAssembler) initOutbox(ctx context.Context) error {
	nc, js, relay, err := startOutboxInfrastructure(ctx, b.cfg, b.outboxStore, b.logger, b.rt, b.closers)
	if err != nil {
		return err
	}
	b.nc = nc
	b.js = js
	b.relay = relay
	return nil
}

func (b *chatAppAssembler) initProbes(_ context.Context) error {
	if err := registerReadinessChecks(b.rt, b.pool, b.nc, b.keyRing); err != nil {
		return fmt.Errorf("register readiness checks: %w", err)
	}
	return nil
}

func (b *chatAppAssembler) initUpstreams(ctx context.Context) error {
	clients, err := openUpstreamClients(ctx, b.cfg, b.chatRepo, b.buildInfo.Version, b.rt, b.logger, b.closers)
	if err != nil {
		return err
	}
	b.clients = clients
	return nil
}

func startOutboxInfrastructure(
	ctx context.Context,
	cfg svccfg.Config,
	outboxStore *repository.OutboxStore,
	logger *slog.Logger,
	rt *telemetry.Runtime,
	closers *closerStack,
) (*nats.Conn, jetstream.JetStream, *outbox.Relay, error) {
	nc, js, err := outbox.ConnectNATS(cfg.Service.Environment, cfg.NATS, cfg.Encryption, logger)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("connect nats jetstream: %w", err)
	}
	closers.add(nc.Close)

	replicas := 1
	if cfg.Service.Environment == sharedcfg.EnvironmentStaging || cfg.Service.Environment == sharedcfg.EnvironmentProd {
		replicas = 3
	}
	if streamErr := outbox.EnsureChatStreams(ctx, js, cfg.Outbox, replicas); streamErr != nil {
		return nil, nil, nil, fmt.Errorf("ensure chat jetstream streams: %w", streamErr)
	}

	pub, err := outbox.NewJetStreamPublisher(js, rt)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("initialize jetstream publisher: %w", err)
	}
	relay, err := outbox.NewRelay(outboxStore, pub, cfg.Outbox, logger, rt)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("initialize outbox relay: %w", err)
	}
	return nc, js, relay, nil
}

type upstreamClients struct {
	authz       service.Authorizer
	groupReader service.GroupMembershipReader
	gdprAck     service.GdprAckClient
	worldDir    service.WorldDirectoryClient
}

func openUpstreamClients(
	ctx context.Context,
	cfg svccfg.Config,
	chatRepo *repository.ChatRepository,
	serviceVersion string,
	rt *telemetry.Runtime,
	logger *slog.Logger,
	closers *closerStack,
) (upstreamClients, error) {
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}
	clientTLS := service.BuildClientTLSConfig(cfg.Upstreams, cfg.Server, cfg.Encryption)

	var out upstreamClients
	uaTarget := strings.TrimSpace(cfg.Upstreams.UserAdminTarget)
	if uaTarget == "" {
		logger.WarnContext(ctx, "USER_ADMIN_GRPC_TARGET unset in local mode; chat authorization and Group listing will fail closed")
		out.authz = service.FailClosedAuthorizer{}
		out.groupReader = service.FailClosedGroupReader{}
		out.gdprAck = service.UnconfiguredGdprAckClient{}
	} else {
		uaConn, err := service.DialGRPCClient(uaTarget, cfg.Service.Environment, serviceVersion, cfg.Upstreams.CallTimeout, clientTLS, rt)
		if err != nil {
			return upstreamClients{}, fmt.Errorf("dial user-admin gRPC target %q: %w", uaTarget, err)
		}
		closers.add(func() {
			if closeErr := uaConn.Close(); closeErr != nil {
				logger.WarnContext(context.Background(), "failed to close user-admin gRPC connection", slog.String("error", closeErr.Error()))
			}
		})
		authz, err := service.NewUserAdminAuthorizer(useradminv1.NewAuthorizationServiceClient(uaConn))
		if err != nil {
			return upstreamClients{}, err
		}
		grpReader, err := service.NewUserAdminGroupReader(useradminv1.NewGroupServiceClient(uaConn))
		if err != nil {
			return upstreamClients{}, err
		}
		gdprAck, err := service.NewUserAdminGdprAckClient(useradminv1.NewGdprServiceClient(uaConn))
		if err != nil {
			return upstreamClients{}, err
		}
		out.authz = authz
		out.groupReader = grpReader
		out.gdprAck = gdprAck
	}

	wrTarget := strings.TrimSpace(cfg.Upstreams.ChatWorldRegistryTarget)
	if wrTarget == "" {
		logger.WarnContext(ctx, "CHAT_WORLD_REGISTRY_GRPC_TARGET unset in local mode; falling back to read-only chat.world_servers lookup")
		localDir, err := service.NewLocalPostgresWorldDirectory(chatRepo)
		if err != nil {
			return upstreamClients{}, err
		}
		out.worldDir = localDir
	} else {
		wrConn, err := service.DialGRPCClient(wrTarget, cfg.Service.Environment, serviceVersion, cfg.Upstreams.CallTimeout, clientTLS, rt)
		if err != nil {
			return upstreamClients{}, fmt.Errorf("dial chat-world-registry gRPC target %q: %w", wrTarget, err)
		}
		closers.add(func() {
			if closeErr := wrConn.Close(); closeErr != nil {
				logger.WarnContext(context.Background(), "failed to close chat-world-registry gRPC connection", slog.String("error", closeErr.Error()))
			}
		})
		worldDir, err := service.NewChatWorldRegistryClient(chatv1.NewChatWorldRegistryServiceClient(wrConn))
		if err != nil {
			return upstreamClients{}, err
		}
		out.worldDir = worldDir
	}

	return out, nil
}

func assembleChatApp(ctx context.Context, cfg svccfg.Config, buildInfo sharedcfg.BuildInfo) (*chatApp, *closerStack, error) {
	b := &chatAppAssembler{
		closers:   &closerStack{},
		cfg:       cfg,
		buildInfo: buildInfo,
	}
	ready := false
	defer func() {
		if !ready {
			b.closers.closeAll()
		}
	}()

	pipeline := []func(context.Context) error{
		b.initTelemetry,
		b.initEncryptedRepos,
		b.initOutbox,
		b.initProbes,
		b.initUpstreams,
	}
	for _, initStep := range pipeline {
		if err := initStep(ctx); err != nil {
			return nil, nil, err
		}
	}

	app, err := b.buildApp()
	if err != nil {
		return nil, nil, err
	}
	ready = true
	return app, b.closers, nil
}

func (b *chatAppAssembler) buildApp() (*chatApp, error) {
	chatSvc, err := service.NewChatService(service.ChatServiceDeps{
		Config:         b.cfg,
		Store:          b.chatRepo,
		Authorizer:     b.clients.authz,
		GroupReader:    b.clients.groupReader,
		WorldDir:       b.clients.worldDir,
		Outbox:         b.relay,
		Logger:         b.logger,
		Telemetry:      b.rt,
		ServiceVersion: b.buildInfo.Version,
	})
	if err != nil {
		return nil, fmt.Errorf("initialize chat service: %w", err)
	}

	var gdprConsumer lifecycleWorker
	if b.cfg.GDPRConsumer.IsEnabled() {
		cons, consErr := service.NewGDPRErasureConsumer(b.js, b.chatRepo, b.clients.gdprAck, b.relay, b.cfg.GDPRConsumer, b.buildInfo.Version, b.logger, b.rt)
		if consErr != nil {
			return nil, fmt.Errorf("initialize gdpr erasure consumer: %w", consErr)
		}
		gdprConsumer = cons
	}

	adminSrv, err := b.rt.NewAdminServer(nil)
	if err != nil {
		return nil, fmt.Errorf("create internal admin server: %w", err)
	}
	grpcSrv, err := transport.NewGRPCServer(b.cfg, b.buildInfo, chatSvc, b.logger, b.rt)
	if err != nil {
		return nil, fmt.Errorf("create grpc server: %w", err)
	}

	return &chatApp{
		runtime:         b.rt,
		adminServer:     adminSrv,
		grpcServer:      grpcSrv,
		outboxRelay:     b.relay,
		gdprConsumer:    gdprConsumer,
		drainNATS:       b.nc.Drain,
		logger:          b.logger,
		shutdownTimeout: b.cfg.Server.ShutdownTimeout,
	}, nil
}

func registerReadinessChecks(
	rt *telemetry.Runtime,
	pool *pgxpool.Pool,
	nc interface{ IsConnected() bool },
	keyRing *sharedcrypto.KeyRing,
) error {
	probes := map[string]func(context.Context) error{
		"encryption_keyring": func(_ context.Context) error {
			if _, ok := keyRing.ActiveVersion(); !ok {
				return errors.New("no active chat encryption key loaded")
			}
			return nil
		},
		"nats": func(_ context.Context) error {
			if !nc.IsConnected() {
				return errors.New("nats connection is not connected")
			}
			return nil
		},
		"postgres": func(checkCtx context.Context) error {
			if pool == nil {
				return errors.New("postgres pool is nil")
			}
			return pool.Ping(checkCtx)
		},
	}
	for _, name := range slices.Sorted(maps.Keys(probes)) {
		if err := rt.Probes().RegisterReadinessCheck(name, probes[name]); err != nil {
			return err
		}
	}
	return nil
}

type serveStopper interface {
	Addr() string
	Serve(ln net.Listener) error
	Shutdown(ctx context.Context) error
}

type grpcServeStopper interface {
	serveStopper
	MarkNotServing()
}

type lifecycleWorker interface {
	Start(ctx context.Context) error
	Shutdown(ctx context.Context) error
}

type chatApp struct {
	runtime         *telemetry.Runtime
	adminServer     serveStopper
	grpcServer      grpcServeStopper
	outboxRelay     lifecycleWorker
	gdprConsumer    lifecycleWorker
	drainNATS       func() error
	logger          *slog.Logger
	shutdownTimeout time.Duration
}

func (a *chatApp) run(ctx context.Context) error {
	logger := a.logger
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}
	adminLn, err := openTCPListener(ctx, "admin", a.adminServer.Addr())
	if err != nil {
		return err
	}
	grpcLn, err := openTCPListener(ctx, "grpc", a.grpcServer.Addr())
	if err != nil {
		if closeErr := adminLn.Close(); closeErr != nil {
			logger.WarnContext(ctx, "failed to close admin listener", slog.String("error", closeErr.Error()))
		}
		return err
	}

	if startErr := a.outboxRelay.Start(ctx); startErr != nil {
		a.closeUnusedListeners(ctx, logger, adminLn, grpcLn)
		return fmt.Errorf("start outbox relay: %w", startErr)
	}
	if a.gdprConsumer != nil {
		if consErr := a.gdprConsumer.Start(ctx); consErr != nil {
			a.closeUnusedListeners(ctx, logger, adminLn, grpcLn)
			return fmt.Errorf("start gdpr erasure consumer: %w", consErr)
		}
	}

	errCh := make(chan error, 2)
	var srvWG sync.WaitGroup
	srvWG.Go(func() {
		if srvErr := a.adminServer.Serve(adminLn); srvErr != nil && !errors.Is(srvErr, http.ErrServerClosed) {
			errCh <- fmt.Errorf("admin server error: %w", srvErr)
		}
	})
	srvWG.Go(func() {
		if srvErr := a.grpcServer.Serve(grpcLn); srvErr != nil {
			errCh <- fmt.Errorf("grpc server error: %w", srvErr)
		}
	})

	logger.InfoContext(ctx, "chat-service listening",
		slog.String("grpc_addr", grpcLn.Addr().String()),
		slog.String("admin_addr", adminLn.Addr().String()),
	)

	var runErr error
	select {
	case <-ctx.Done():
		logger.InfoContext(context.Background(), "shutdown signal received; starting Eco Modus graceful drain")
	case srvErr := <-errCh:
		runErr = srvErr
		logger.ErrorContext(ctx, "server exited unexpectedly; shutting down", slog.String("error", srvErr.Error()))
	}

	shutErr := a.shutdown()
	srvWG.Wait()
	return errors.Join(runErr, shutErr)
}

func (a *chatApp) shutdown() error {
	timeout := a.shutdownTimeout
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	shutCtx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	if a.runtime != nil {
		a.runtime.Probes().MarkNotReady()
	}
	a.grpcServer.MarkNotServing()

	var errs []error
	if err := a.grpcServer.Shutdown(shutCtx); err != nil {
		errs = append(errs, fmt.Errorf("grpc shutdown: %w", err))
	}
	if a.gdprConsumer != nil {
		if err := a.gdprConsumer.Shutdown(shutCtx); err != nil {
			errs = append(errs, fmt.Errorf("gdpr consumer shutdown: %w", err))
		}
	}
	if err := a.outboxRelay.Shutdown(shutCtx); err != nil {
		errs = append(errs, fmt.Errorf("outbox relay shutdown: %w", err))
	}
	if a.drainNATS != nil {
		if err := a.drainNATS(); err != nil {
			errs = append(errs, fmt.Errorf("nats drain: %w", err))
		}
	}
	if err := a.adminServer.Shutdown(shutCtx); err != nil {
		errs = append(errs, fmt.Errorf("admin server shutdown: %w", err))
	}
	return errors.Join(errs...)
}

func (a *chatApp) closeUnusedListeners(ctx context.Context, logger *slog.Logger, adminLn, grpcLn net.Listener) {
	if closeErr := adminLn.Close(); closeErr != nil {
		logger.WarnContext(ctx, "failed to close admin listener", slog.String("error", closeErr.Error()))
	}
	if closeErr := grpcLn.Close(); closeErr != nil {
		logger.WarnContext(ctx, "failed to close grpc listener", slog.String("error", closeErr.Error()))
	}
}

func openTCPListener(ctx context.Context, label, addr string) (net.Listener, error) {
	var lc net.ListenConfig
	ln, err := lc.Listen(ctx, "tcp", addr)
	if err != nil {
		return nil, fmt.Errorf("listen %s %s: %w", label, addr, err)
	}
	return ln, nil
}
