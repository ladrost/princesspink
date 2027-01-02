// SPDX-License-Identifier: BSD-3-Clause

// Command attr-waking-heart-rate runs PrincessPink's Eco Modus Tier 2A
// Stateless Lifecycle Resting Heart Rate and Age-Stage Reference Band
// Attribute Calculator microservice (Concept §2.4, §2.8, §4.3, ADR-0003,
// ADR-0004, ADR-0005, ADR-0006, ADR-0007, ADR-0012, ADR-0014, ADR-0018,
// ADR-0023, ADR-0024).
//
// Subcommands:
//
//   - serve: starts the internal Post-Quantum Hybrid mTLS gRPC server exposing
//     princesspink.attribute.v1.AttributeCalculatorService.Calculate alongside
//     internal /healthz, /readyz, and /metrics probes with Eco Modus SIGTERM
//     graceful draining.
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

	sharedcfg "github.com/ladrost/princesspink/libs/config"
	"github.com/ladrost/princesspink/libs/logging"
	"github.com/ladrost/princesspink/libs/telemetry"
	svccfg "github.com/ladrost/princesspink/services/attr-waking-heart-rate/internal/config"
	"github.com/ladrost/princesspink/services/attr-waking-heart-rate/internal/service"
	"github.com/ladrost/princesspink/services/attr-waking-heart-rate/internal/transport"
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
		if _, writeErr := fmt.Fprintf(os.Stderr, "attr-waking-heart-rate: %v\n", err); writeErr != nil {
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
		_, err := fmt.Fprintf(stdout, "attr-waking-heart-rate version=%s commit=%s build_date=%s\n",
			buildInfo.Version, buildInfo.Commit, buildInfo.BuildDate)
		return err
	case "healthcheck":
		return runHealthcheck(ctx, subArgs)
	case "serve":
		return runServe(ctx, subArgs, buildInfo)
	default:
		return fmt.Errorf("unknown subcommand %q (expected one of: serve, healthcheck, version)", subcmd)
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
	if err = errors.Join(readErr, closeErr); err != nil {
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
) (*wakingHeartRateApp, func(), error) {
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

	calc, err := service.NewCalculator(buildInfo.Version, logger, rt)
	if err != nil {
		runCleanups()
		return nil, nil, fmt.Errorf("initialize waking heart rate calculator: %w", err)
	}

	adminSrv, err := rt.NewAdminServer()
	if err != nil {
		runCleanups()
		return nil, nil, fmt.Errorf("create internal admin server: %w", err)
	}
	grpcSrv, err := transport.NewGRPCServer(cfg, buildInfo, calc, logger, rt)
	if err != nil {
		runCleanups()
		return nil, nil, fmt.Errorf("create grpc server: %w", err)
	}

	app := &wakingHeartRateApp{
		runtime:         rt,
		adminServer:     adminSrv,
		grpcServer:      grpcSrv,
		logger:          logger,
		shutdownTimeout: cfg.Server.ShutdownTimeout,
	}
	return app, runCleanups, nil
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

type wakingHeartRateApp struct {
	runtime         *telemetry.Runtime
	adminServer     serveRuntimeServer
	grpcServer      serveGRPCServer
	logger          *slog.Logger
	shutdownTimeout time.Duration
}

func (a *wakingHeartRateApp) openListeners(ctx context.Context) (net.Listener, net.Listener, error) {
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

func (a *wakingHeartRateApp) run(ctx context.Context) error {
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

	errCh := make(chan error, 2)
	var wg sync.WaitGroup
	wg.Go(func() { errCh <- a.adminServer.Serve(adminLn) })
	wg.Go(func() { errCh <- a.grpcServer.Serve(grpcLn) })

	logger.InfoContext(ctx, "attr-waking-heart-rate serving",
		slog.String("grpc_addr", grpcLn.Addr().String()),
		slog.String("admin_addr", adminLn.Addr().String()),
	)

	var serveErr error
	select {
	case <-ctx.Done():
		logger.InfoContext(context.Background(), "shutdown signal received; beginning graceful drain")
	case serveErr = <-errCh:
	}

	errs := a.gracefulDrain(serveErr)
	wg.Wait()
	close(errCh)
	for srvErr := range errCh {
		errs = append(errs, srvErr)
	}
	return errors.Join(errs...)
}

func (a *wakingHeartRateApp) gracefulDrain(serveErr error) []error {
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
	if err := a.adminServer.Shutdown(drainCtx); err != nil {
		errs = append(errs, fmt.Errorf("shutdown admin server: %w", err))
	}
	return errs
}
