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
//   - bootstrap: executes the sealed one-time SERIALIZABLE initial SYSTEM_ADMIN
//     setup transaction from BOOTSTRAP_ADMIN_EMAIL_FILE and
//     BOOTSTRAP_ADMIN_PASSWORD_FILE (idempotent exit 0 once sealed; ADR-0017).
//   - admin-recover-mfa: executes audited two-person private-cluster break-glass
//     SYSTEM_ADMIN MFA reset (--admin-uuid, --reason; docs/SETUP.md §5.3).
//   - gdpr-sweep: executes one replica-safe GDPR Art. 5(1)(e) retention and
//     due scheduled Art. 17 erasure sweep (advisory lock + FOR UPDATE SKIP LOCKED).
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
	characterv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/character/v1"
	chatv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/chat/v1"
	websitev1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/website/v1"
	"github.com/ladrost/princesspink/libs/telemetry"
	"github.com/ladrost/princesspink/libs/uuid"
	svccfg "github.com/ladrost/princesspink/services/user-admin/internal/config"
	uacrypto "github.com/ladrost/princesspink/services/user-admin/internal/crypto"
	"github.com/ladrost/princesspink/services/user-admin/internal/domain"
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
	var subArgs []string
	if len(args) > 0 {
		subcmd = args[0]
		subArgs = args[1:]
	}

	buildInfo := sharedcfg.NewBuildInfo(Version, Commit, BuildDate)

	switch subcmd {
	case "version", "--version", "-v":
		_, err := fmt.Fprintf(stdout, "user-admin version=%s commit=%s build_date=%s\n",
			buildInfo.Version, buildInfo.Commit, buildInfo.BuildDate)
		return err
	case "migrate":
		return runMigrate(ctx, buildInfo)
	case "bootstrap":
		return runBootstrap(ctx, subArgs, stdout, buildInfo)
	case "admin-recover-mfa":
		return runAdminRecoverMFA(ctx, subArgs, stdout, buildInfo)
	case "gdpr-sweep":
		return runGdprSweep(ctx, subArgs, stdout, buildInfo)
	case "healthcheck":
		return runHealthcheck(ctx, subArgs)
	case "serve":
		return runServe(ctx, buildInfo)
	default:
		return fmt.Errorf("unknown subcommand %q (expected one of: serve, migrate, bootstrap, admin-recover-mfa, gdpr-sweep, healthcheck, version)", subcmd)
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
		return fmt.Errorf("healthcheck does not accept unexpected positional arguments: %v", fs.Args())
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
	if _, drainErr := io.Copy(io.Discard, resp.Body); drainErr != nil {
		_ = resp.Body.Close() //nolint:errcheck // best-effort close after body read failure
		return fmt.Errorf("drain healthcheck response body: %w", drainErr)
	}
	if closeErr := resp.Body.Close(); closeErr != nil {
		return fmt.Errorf("close healthcheck response body: %w", closeErr)
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("healthcheck %s returned status %d", target.String(), resp.StatusCode)
	}
	return nil
}

type cliStorage struct {
	logger        *slog.Logger
	pool          *pgxpool.Pool
	kek           *sharedcrypto.KEKPrivateKey
	keyRing       *sharedcrypto.KeyRing
	auditRecorder *repository.AuditRecorder
	outboxStore   *repository.OutboxStore
	userRepo      *repository.UserRepository
}

func (s *cliStorage) Close() {
	if s.keyRing != nil {
		s.keyRing.Zeroize()
	}
	if s.pool != nil {
		s.pool.Close()
	}
}

func openCLIStorage(
	ctx context.Context,
	logCfg sharedcfg.LogConfig,
	svcInfo sharedcfg.ServiceInfo,
	pgCfg sharedcfg.PostgresConfig,
	encCfg sharedcfg.EncryptionConfig,
	buildInfo sharedcfg.BuildInfo,
) (*cliStorage, error) {
	logger, _, err := logging.New(logging.Config{
		Log:     logCfg,
		Service: svcInfo,
		Build:   buildInfo,
	})
	if err != nil {
		return nil, fmt.Errorf("initialize logger: %w", err)
	}

	pool, err := repository.NewPool(ctx, pgCfg, svcInfo.Environment, encCfg)
	if err != nil {
		return nil, fmt.Errorf("connect postgresql 19+: %w", err)
	}
	cleanupPool := true
	defer func() {
		if cleanupPool {
			pool.Close()
		}
	}()

	if _, baselineErr := repository.VerifyPostgresBaseline(ctx, pool); baselineErr != nil {
		return nil, fmt.Errorf("verify postgresql 19+ baseline: %w", baselineErr)
	}

	kek, err := repository.DeriveKEK(encCfg)
	if err != nil {
		return nil, fmt.Errorf("derive USER_ADMIN_KEK_FILE: %w", err)
	}

	keyRing, err := repository.LoadKeyRing(ctx, pool, kek)
	if err != nil {
		return nil, fmt.Errorf("load user_admin encryption keyring: %w", err)
	}
	cleanupRing := true
	defer func() {
		if cleanupRing {
			keyRing.Zeroize()
		}
	}()

	auditRecorder, err := repository.NewAuditRecorder(keyRing, buildInfo.Version)
	if err != nil {
		return nil, fmt.Errorf("create audit recorder: %w", err)
	}
	outboxStore, err := repository.NewOutboxStore(pool, keyRing)
	if err != nil {
		return nil, fmt.Errorf("create outbox store: %w", err)
	}
	userRepo, err := repository.NewUserRepository(pool)
	if err != nil {
		return nil, fmt.Errorf("create user repository: %w", err)
	}

	cleanupPool = false
	cleanupRing = false
	return &cliStorage{
		logger:        logger,
		pool:          pool,
		kek:           kek,
		keyRing:       keyRing,
		auditRecorder: auditRecorder,
		outboxStore:   outboxStore,
		userRepo:      userRepo,
	}, nil
}

func runBootstrap(ctx context.Context, args []string, stdout io.Writer, buildInfo sharedcfg.BuildInfo) error {
	if len(args) > 0 {
		return fmt.Errorf("bootstrap subcommand does not accept positional flags or arguments (configure via BOOTSTRAP_ADMIN_*_FILE)")
	}

	cfg, err := svccfg.LoadBootstrap(ctx)
	if err != nil {
		return fmt.Errorf("load bootstrap configuration: %w", err)
	}

	store, err := openCLIStorage(ctx, cfg.Log, cfg.Service, cfg.Postgres, cfg.Encryption, buildInfo)
	if err != nil {
		return err
	}
	defer store.Close()

	erasureKeyRepo, err := repository.NewUserErasureKeyRepository(store.pool)
	if err != nil {
		return fmt.Errorf("create user erasure key repository: %w", err)
	}
	governanceRepo, err := repository.NewGovernanceRepository(store.pool, store.keyRing)
	if err != nil {
		return fmt.Errorf("create governance repository: %w", err)
	}
	ecoPolicyRepo, err := repository.NewEcoPolicyRepository(store.pool, store.keyRing)
	if err != nil {
		return fmt.Errorf("create eco policy repository: %w", err)
	}

	passwordHasher, err := uacrypto.NewPasswordHasher(cfg.Argon2, store.keyRing)
	if err != nil {
		return fmt.Errorf("create password hasher: %w", err)
	}
	blindIndexer, err := uacrypto.NewBlindIndexerFromConfig(cfg.Encryption, 1)
	if err != nil {
		return fmt.Errorf("create blind indexer: %w", err)
	}
	defer blindIndexer.Zeroize()

	aeadAlg := sharedcrypto.AlgAES256GCM
	if cfg.Encryption.AEADAlgorithm == sharedcfg.AEADAlgorithmXChaCha20Poly1305 {
		aeadAlg = sharedcrypto.AlgXChaCha20Poly1305
	}
	erasureKeyMgr, err := uacrypto.NewUserErasureKeyManager(store.kek, aeadAlg, erasureKeyRepo)
	if err != nil {
		return fmt.Errorf("create user erasure key manager: %w", err)
	}

	defaultEcoProfile := domain.EcoModeProfileBalanced
	if parsedProfile, pErr := domain.ParseEcoModeProfile(string(cfg.EcoMode.Profile)); pErr == nil {
		defaultEcoProfile = parsedProfile
	}

	bootstrapSvc, err := service.NewBootstrapService(service.BootstrapServiceDeps{
		Environment:       cfg.Service.Environment,
		DefaultEcoProfile: defaultEcoProfile,
		ServiceVersion:    buildInfo.Version,
		ReadDB:            store.pool,
		Transactor:        repository.NewPoolTransactor(store.pool),
		Users:             store.userRepo,
		ErasureKeys:       erasureKeyRepo,
		Governance:        governanceRepo,
		EcoPolicies:       ecoPolicyRepo,
		Audit:             store.auditRecorder,
		Outbox:            store.outboxStore,
		Passwords:         passwordHasher,
		BlindIndex:        blindIndexer,
		ErasureKeyManager: erasureKeyMgr,
		Logger:            store.logger,
	})
	if err != nil {
		return fmt.Errorf("initialize bootstrap service: %w", err)
	}

	out, err := bootstrapSvc.BootstrapSystemAdmin(ctx, service.BootstrapSystemAdminInput{
		Email:                 cfg.Bootstrap.Email.Expose(),
		Password:              cfg.Bootstrap.Password.Expose(),
		DisplayName:           cfg.Bootstrap.DisplayName,
		ForcePasswordRotation: cfg.Bootstrap.ForcePasswordRotationEnabled(),
		Environment:           string(cfg.Service.Environment),
		IdempotentCLI:         true,
	})
	if err != nil {
		return fmt.Errorf("bootstrap initial SYSTEM_ADMIN: %w", err)
	}

	_, err = fmt.Fprintf(stdout, "user-admin bootstrap completed admin_user_id=%s already_sealed=%t\n",
		out.AdminUserID.String(), out.AlreadySealed)
	return err
}

type adminRecoverMFAFlags struct {
	AdminUserID uuid.UserID
	Reason      string
}

func parseAdminRecoverMFAArgs(args []string) (adminRecoverMFAFlags, error) {
	fs := flag.NewFlagSet("admin-recover-mfa", flag.ContinueOnError)
	fs.SetOutput(io.Discard)

	var (
		rawAdminUUID string
		reason       string
	)
	fs.StringVar(&rawAdminUUID, "admin-uuid", "", "UUIDv7 of the SYSTEM_ADMIN account requiring break-glass MFA recovery")
	fs.StringVar(&reason, "reason", "", "Mandatory two-person incident ticket or approval reference")

	if err := fs.Parse(args); err != nil {
		return adminRecoverMFAFlags{}, fmt.Errorf("parse admin-recover-mfa flags: %w", err)
	}
	if fs.NArg() > 0 {
		return adminRecoverMFAFlags{}, fmt.Errorf("admin-recover-mfa does not accept unexpected positional arguments: %v", fs.Args())
	}

	adminID, err := uuid.ParseUserID(strings.TrimSpace(rawAdminUUID))
	if err != nil {
		return adminRecoverMFAFlags{}, fmt.Errorf("--admin-uuid must be a valid non-nil UUIDv7: %w", err)
	}
	cleanReason, err := domain.ValidateRequiredSafeText("reason", reason, domain.MinGovernanceRationaleLength, domain.MaxGovernanceRationaleLength)
	if err != nil {
		return adminRecoverMFAFlags{}, fmt.Errorf("--reason is required: %w", err)
	}
	return adminRecoverMFAFlags{
		AdminUserID: adminID,
		Reason:      cleanReason,
	}, nil
}

func runAdminRecoverMFA(ctx context.Context, args []string, stdout io.Writer, buildInfo sharedcfg.BuildInfo) error {
	parsed, err := parseAdminRecoverMFAArgs(args)
	if err != nil {
		return err
	}

	cfg, err := svccfg.LoadAdminRecoverMFA(ctx)
	if err != nil {
		return fmt.Errorf("load admin-recover-mfa configuration: %w", err)
	}

	store, err := openCLIStorage(ctx, cfg.Log, cfg.Service, cfg.Postgres, cfg.Encryption, buildInfo)
	if err != nil {
		return err
	}
	defer store.Close()

	sessionRepo, err := repository.NewSessionRepository(store.pool)
	if err != nil {
		return fmt.Errorf("create session repository: %w", err)
	}
	mfaRepo, err := repository.NewMFARepository(store.pool)
	if err != nil {
		return fmt.Errorf("create MFA repository: %w", err)
	}

	recoverySvc, err := service.NewBreakGlassRecoveryService(service.BreakGlassRecoveryDeps{
		ServiceVersion: buildInfo.Version,
		PresenceTTL:    cfg.SessionPresenceTTL,
		ReadDB:         store.pool,
		Transactor:     repository.NewPoolTransactor(store.pool),
		Users:          store.userRepo,
		Sessions:       sessionRepo,
		MFA:            mfaRepo,
		Audit:          store.auditRecorder,
		Outbox:         store.outboxStore,
		Logger:         store.logger,
	})
	if err != nil {
		return fmt.Errorf("initialize break-glass MFA recovery service: %w", err)
	}

	out, err := recoverySvc.RecoverAdminMFA(ctx, service.RecoverAdminMFAInput{
		AdminUserID: parsed.AdminUserID,
		Reason:      parsed.Reason,
	})
	if err != nil {
		return fmt.Errorf("recover SYSTEM_ADMIN MFA: %w", err)
	}

	_, err = fmt.Fprintf(stdout, "user-admin admin-recover-mfa completed admin_user_id=%s revoked_sessions=%d\n",
		out.AdminUserID.String(), out.RevokedSessionCount)
	return err
}

type gdprSweepFlags struct {
	Once   bool
	DryRun bool
}

func parseGdprSweepArgs(args []string) (gdprSweepFlags, error) {
	fs := flag.NewFlagSet("gdpr-sweep", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	var (
		once   bool
		dryRun bool
	)
	fs.BoolVar(&once, "once", true, "Execute a single advisory-locked GDPR retention sweep cycle and exit")
	fs.BoolVar(&dryRun, "dry-run", false, "Inspect pending GDPR retention/erasure candidates without mutating any records")
	if err := fs.Parse(args); err != nil {
		return gdprSweepFlags{}, fmt.Errorf("parse gdpr-sweep flags: %w", err)
	}
	if fs.NArg() > 0 {
		return gdprSweepFlags{}, fmt.Errorf("gdpr-sweep does not accept unexpected positional arguments: %v", fs.Args())
	}
	if dryRun && !once {
		return gdprSweepFlags{}, errors.New("gdpr-sweep --dry-run requires --once=true")
	}
	return gdprSweepFlags{Once: once, DryRun: dryRun}, nil
}

func runGdprSweep(ctx context.Context, args []string, stdout io.Writer, buildInfo sharedcfg.BuildInfo) error {
	return runGdprSweepWithClock(ctx, args, stdout, buildInfo, nil)
}

func runGdprSweepWithClock(ctx context.Context, args []string, stdout io.Writer, buildInfo sharedcfg.BuildInfo, nowFn func() time.Time) error {
	parsed, err := parseGdprSweepArgs(args)
	if err != nil {
		return err
	}
	once := parsed.Once
	dryRun := parsed.DryRun

	cfg, err := svccfg.LoadGDPRSweep(ctx)
	if err != nil {
		return fmt.Errorf("load gdpr-sweep configuration: %w", err)
	}

	store, err := openCLIStorage(ctx, cfg.Log, cfg.Service, cfg.Postgres, cfg.Encryption, buildInfo)
	if err != nil {
		return err
	}
	defer store.Close()

	erasureKeyRepo, err := repository.NewUserErasureKeyRepository(store.pool)
	if err != nil {
		return fmt.Errorf("create user erasure key repository: %w", err)
	}
	consentRepo, err := repository.NewConsentRepository(store.pool)
	if err != nil {
		return fmt.Errorf("create consent repository: %w", err)
	}
	tokenRepo, err := repository.NewAuthTokenRepository(store.pool)
	if err != nil {
		return fmt.Errorf("create auth token repository: %w", err)
	}
	sessionRepo, err := repository.NewSessionRepository(store.pool)
	if err != nil {
		return fmt.Errorf("create session repository: %w", err)
	}
	mfaRepo, err := repository.NewMFARepository(store.pool)
	if err != nil {
		return fmt.Errorf("create mfa repository: %w", err)
	}
	groupRepo, err := repository.NewGroupRepository(store.pool, store.keyRing)
	if err != nil {
		return fmt.Errorf("create group repository: %w", err)
	}
	governanceRepo, err := repository.NewGovernanceRepository(store.pool, store.keyRing)
	if err != nil {
		return fmt.Errorf("create governance repository: %w", err)
	}
	gdprRepo, err := repository.NewGdprRepository(store.pool, store.keyRing)
	if err != nil {
		return fmt.Errorf("create gdpr repository: %w", err)
	}

	aeadAlg, err := sharedcrypto.ParseAlgorithm(string(cfg.Encryption.AEADAlgorithm))
	if err != nil {
		return fmt.Errorf("parse encryption AEAD algorithm: %w", err)
	}
	erasureKeyMgr, err := uacrypto.NewUserErasureKeyManager(store.kek, aeadAlg, erasureKeyRepo)
	if err != nil {
		return fmt.Errorf("initialize user erasure key manager: %w", err)
	}
	passwordHasher, err := uacrypto.NewPasswordHasher(cfg.Argon2, store.keyRing)
	if err != nil {
		return fmt.Errorf("initialize password hasher: %w", err)
	}
	totpEngine, err := uacrypto.NewTOTPEngine("PrincessPink", store.keyRing)
	if err != nil {
		return fmt.Errorf("initialize totp engine: %w", err)
	}

	txRunner := repository.NewPoolTransactor(store.pool)
	fullCfg := svccfg.Config{
		Service:    cfg.Service,
		Postgres:   cfg.Postgres,
		Encryption: cfg.Encryption,
		Log:        cfg.Log,
		AuthPolicy: cfg.AuthPolicy,
		GDPR:       cfg.GDPR,
		Argon2:     cfg.Argon2,
	}

	gdprSvc, err := service.NewGdprService(service.GdprServiceDeps{
		Config:            fullCfg,
		ServiceVersion:    buildInfo.Version,
		ReadDB:            store.pool,
		Transactor:        txRunner,
		Users:             store.userRepo,
		ErasureKeys:       erasureKeyRepo,
		Consents:          consentRepo,
		Sessions:          sessionRepo,
		MFA:               mfaRepo,
		Tokens:            tokenRepo,
		Groups:            groupRepo,
		Governance:        governanceRepo,
		Gdpr:              gdprRepo,
		Audit:             store.auditRecorder,
		Outbox:            store.outboxStore,
		Passwords:         passwordHasher,
		TOTP:              totpEngine,
		ErasureKeyManager: erasureKeyMgr,
		Logger:            store.logger,
		Now:               nowFn,
	})
	if err != nil {
		return fmt.Errorf("initialize gdpr service: %w", err)
	}

	sweeper, err := service.NewGdprSweeper(service.GdprSweeperDeps{
		Config:      cfg.GDPR,
		ReadDB:      store.pool,
		Transactor:  txRunner,
		GdprService: gdprSvc,
		Gdpr:        gdprRepo,
		Sessions:    sessionRepo,
		Tokens:      tokenRepo,
		Groups:      groupRepo,
		Governance:  governanceRepo,
		Logger:      store.logger,
		Now:         nowFn,
	})
	if err != nil {
		return fmt.Errorf("initialize gdpr sweeper: %w", err)
	}

	if !once {
		sweeper.Start(ctx)
		<-ctx.Done()
		shutCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		return sweeper.Shutdown(shutCtx)
	}

	var (
		report   service.GdprSweepReport
		sweepErr error
	)
	if dryRun {
		report, sweepErr = sweeper.DryRunOnce(ctx)
	} else {
		report, sweepErr = sweeper.RunOnce(ctx)
	}
	if sweepErr != nil {
		return fmt.Errorf("execute gdpr-sweep cycle: %w", sweepErr)
	}

	_, err = fmt.Fprintf(
		stdout,
		"user-admin gdpr-sweep completed dry_run=%t lock_acquired=%t executed_erasures=%d purged_exports=%d purged_tokens=%d purged_sessions=%d expired_invitations=%d scrubbed_notes=%d cleared_ban_holds=%d overdue_requests=%d\n",
		dryRun,
		report.AdvisoryLockAcquired,
		report.ExecutedErasures,
		report.PurgedExportArtifacts,
		report.PurgedExpiredTokens,
		report.PurgedExpiredSessions,
		report.ExpiredInvitations,
		report.ScrubbedPromotionNotes,
		report.ClearedExpiredBanHolds,
		report.OverdueRequests,
	)
	return err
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

type serveHooks struct {
	Clock               func() time.Time
	Notifications       service.NotificationDispatcher
	EmailChangeNotifier service.EmailChangeNotifier
	CharacterVerifier   service.CharacterOwnershipVerifier
	ExportCollectors    []service.UserDataExportCollector
	OnReady             func(adminAddr, grpcAddr string)
}

func runServe(ctx context.Context, buildInfo sharedcfg.BuildInfo) error {
	return runServeWithHooks(ctx, buildInfo, serveHooks{})
}

func runServeWithHooks(ctx context.Context, buildInfo sharedcfg.BuildInfo, hooks serveHooks) error {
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

	userRepo, err := repository.NewUserRepository(pool)
	if err != nil {
		return fmt.Errorf("create user repository: %w", err)
	}
	erasureKeyRepo, err := repository.NewUserErasureKeyRepository(pool)
	if err != nil {
		return fmt.Errorf("create user erasure key repository: %w", err)
	}
	consentRepo, err := repository.NewConsentRepository(pool)
	if err != nil {
		return fmt.Errorf("create consent repository: %w", err)
	}
	tokenRepo, err := repository.NewAuthTokenRepository(pool)
	if err != nil {
		return fmt.Errorf("create auth token repository: %w", err)
	}
	sessionRepo, err := repository.NewSessionRepository(pool)
	if err != nil {
		return fmt.Errorf("create session repository: %w", err)
	}
	mfaRepo, err := repository.NewMFARepository(pool)
	if err != nil {
		return fmt.Errorf("create mfa repository: %w", err)
	}
	groupRepo, err := repository.NewGroupRepository(pool, keyRing)
	if err != nil {
		return fmt.Errorf("init group repository: %w", err)
	}

	blindIndexer, err := uacrypto.NewBlindIndexerFromConfig(cfg.Encryption, 1)
	if err != nil {
		return fmt.Errorf("initialize blind indexer: %w", err)
	}
	defer blindIndexer.Zeroize()

	aeadAlg, err := sharedcrypto.ParseAlgorithm(string(cfg.Encryption.AEADAlgorithm))
	if err != nil {
		return fmt.Errorf("parse encryption AEAD algorithm: %w", err)
	}
	erasureKeyMgr, err := uacrypto.NewUserErasureKeyManager(kek, aeadAlg, erasureKeyRepo)
	if err != nil {
		return fmt.Errorf("initialize user erasure key manager: %w", err)
	}

	passwordHasher, err := uacrypto.NewPasswordHasher(cfg.Argon2, keyRing)
	if err != nil {
		return fmt.Errorf("initialize password hasher: %w", err)
	}

	var jwtOpts []uacrypto.JWTOption
	if hooks.Clock != nil {
		jwtOpts = append(jwtOpts, uacrypto.WithJWTClock(hooks.Clock))
	}
	jwtMgr, err := uacrypto.NewJWTManagerFromConfig(cfg.JWT, jwtOpts...)
	if err != nil {
		return fmt.Errorf("initialize jwt manager: %w", err)
	}
	defer jwtMgr.Zeroize()

	totpEngine, err := uacrypto.NewTOTPEngine(cfg.AuthPolicy.TOTPIssuer, keyRing)
	if err != nil {
		return fmt.Errorf("initialize totp engine: %w", err)
	}

	webAuthnEngine, err := uacrypto.NewWebAuthnEngine(uacrypto.WebAuthnConfig{
		RPID:                    cfg.AuthPolicy.WebAuthnRPID,
		RPName:                  cfg.AuthPolicy.WebAuthnRPName,
		AllowedOrigins:          cfg.AuthPolicy.WebAuthnAllowedOrigins,
		RequireUserVerification: cfg.AuthPolicy.WebAuthnRequireUserVerification,
		ChallengeTTL:            cfg.AuthPolicy.MFAChallengeTTL,
	}, keyRing)
	if err != nil {
		return fmt.Errorf("initialize webauthn engine: %w", err)
	}

	recoveryEngine, err := uacrypto.NewRecoveryCodeEngine(blindIndexer.Ring(), passwordHasher)
	if err != nil {
		return fmt.Errorf("initialize recovery code engine: %w", err)
	}

	rolePresenceMetrics, err := telemetry.NewRolePresenceMetrics(rt.Meter("princesspink.useradmin"))
	if err != nil {
		return fmt.Errorf("initialize role presence metrics: %w", err)
	}
	presenceRecorder := service.NewTelemetryPresenceRecorder(rolePresenceMetrics, logger)
	gdprSLAMetrics, err := service.NewTelemetryGdprMetrics(rt.Meter("princesspink.useradmin"), logger)
	if err != nil {
		return fmt.Errorf("initialize gdpr sla metrics: %w", err)
	}
	challengeStore := service.NewMemoryChallengeStore(service.DefaultMaxPendingChallenges)

	authSvc, err := service.NewAuthService(service.AuthServiceDeps{
		Config:            cfg,
		ServiceVersion:    buildInfo.Version,
		ReadDB:            pool,
		Transactor:        foundation.Transactor(),
		Users:             userRepo,
		ErasureKeys:       erasureKeyRepo,
		Consents:          consentRepo,
		Tokens:            tokenRepo,
		Sessions:          sessionRepo,
		MFA:               mfaRepo,
		Audit:             auditRecorder,
		Outbox:            outboxStore,
		Passwords:         passwordHasher,
		BlindIndex:        blindIndexer,
		ErasureKeyManager: erasureKeyMgr,
		JWT:               jwtMgr,
		TOTP:              totpEngine,
		WebAuthn:          webAuthnEngine,
		RecoveryCodes:     recoveryEngine,
		Challenges:        challengeStore,
		Presence:          presenceRecorder,
		Notifications:     hooks.Notifications,
		Logger:            logger,
		Now:               hooks.Clock,
	})
	if err != nil {
		return fmt.Errorf("initialize auth service: %w", err)
	}

	userSvc, err := service.NewUserService(service.UserServiceDeps{
		Config:              cfg,
		ServiceVersion:      buildInfo.Version,
		ReadDB:              pool,
		Transactor:          foundation.Transactor(),
		Users:               userRepo,
		ErasureKeys:         erasureKeyRepo,
		Sessions:            sessionRepo,
		MFA:                 mfaRepo,
		Audit:               auditRecorder,
		Outbox:              outboxStore,
		Passwords:           passwordHasher,
		ErasureKeyManager:   erasureKeyMgr,
		JWT:                 jwtMgr,
		TOTP:                totpEngine,
		WebAuthn:            webAuthnEngine,
		RecoveryCodes:       recoveryEngine,
		Challenges:          challengeStore,
		EmailChangeTokens:   tokenRepo,
		BlindIndex:          blindIndexer,
		Presence:            presenceRecorder,
		EmailChangeNotifier: hooks.EmailChangeNotifier,
		Logger:              logger,
		Now:                 hooks.Clock,
	})
	if err != nil {
		return fmt.Errorf("initialize user service: %w", err)
	}

	charVerifier := hooks.CharacterVerifier
	exportCollectors := hooks.ExportCollectors
	if charVerifier == nil || len(exportCollectors) == 0 {
		wiredVerifier, wiredCollectors, upstreamConns, wireErr := openUpstreamClients(cfg, buildInfo.Version, rt, logger)
		if wireErr != nil {
			return fmt.Errorf("wire upstream mTLS gRPC clients: %w", wireErr)
		}
		defer closeUpstreamConns(ctx, upstreamConns, logger)
		if charVerifier == nil {
			charVerifier = wiredVerifier
		}
		if len(exportCollectors) == 0 {
			exportCollectors = wiredCollectors
		}
	}

	groupSvc, err := service.NewGroupService(service.GroupServiceDeps{
		Config:            cfg,
		ServiceVersion:    buildInfo.Version,
		ReadDB:            pool,
		Transactor:        foundation.Transactor(),
		Users:             userRepo,
		Sessions:          sessionRepo,
		Groups:            groupRepo,
		Audit:             auditRecorder,
		Outbox:            outboxStore,
		CharacterVerifier: charVerifier,
		Logger:            logger,
		Now:               hooks.Clock,
	})
	if err != nil {
		return fmt.Errorf("initialize group service: %w", err)
	}

	governanceRepo, err := repository.NewGovernanceRepository(pool, keyRing)
	if err != nil {
		return fmt.Errorf("create governance repository: %w", err)
	}
	ecoPolicyRepo, err := repository.NewEcoPolicyRepository(pool, keyRing)
	if err != nil {
		return fmt.Errorf("create eco policy repository: %w", err)
	}

	roleGovernanceSvc, err := service.NewRoleGovernanceService(service.RoleGovernanceServiceDeps{
		Config:            cfg,
		ServiceVersion:    buildInfo.Version,
		ReadDB:            pool,
		Transactor:        foundation.Transactor(),
		Users:             userRepo,
		ErasureKeys:       erasureKeyRepo,
		Governance:        governanceRepo,
		EcoPolicies:       ecoPolicyRepo,
		Groups:            groupRepo,
		Sessions:          sessionRepo,
		MFA:               mfaRepo,
		Tokens:            tokenRepo,
		Audit:             auditRecorder,
		Outbox:            outboxStore,
		Passwords:         passwordHasher,
		BlindIndex:        blindIndexer,
		ErasureKeyManager: erasureKeyMgr,
		CharacterVerifier: charVerifier,
		Presence:          presenceRecorder,
		Logger:            logger,
		Now:               hooks.Clock,
	})
	if err != nil {
		return fmt.Errorf("initialize role governance service: %w", err)
	}

	ecoPolicySvc, err := service.NewEcoPolicyService(service.EcoPolicyServiceDeps{
		Config:         cfg,
		ServiceVersion: buildInfo.Version,
		ReadDB:         pool,
		Transactor:     foundation.Transactor(),
		Users:          userRepo,
		Sessions:       sessionRepo,
		Groups:         groupRepo,
		EcoPolicies:    ecoPolicyRepo,
		Prewarming:     challengeStore,
		Audit:          auditRecorder,
		Outbox:         outboxStore,
		Logger:         logger,
		Now:            hooks.Clock,
	})
	if err != nil {
		return fmt.Errorf("initialize eco policy service: %w", err)
	}

	gdprRepo, err := repository.NewGdprRepository(pool, keyRing)
	if err != nil {
		return fmt.Errorf("create gdpr repository: %w", err)
	}
	gdprSvc, err := service.NewGdprService(service.GdprServiceDeps{
		Config:            cfg,
		ServiceVersion:    buildInfo.Version,
		ReadDB:            pool,
		Transactor:        foundation.Transactor(),
		Users:             userRepo,
		ErasureKeys:       erasureKeyRepo,
		Consents:          consentRepo,
		Sessions:          sessionRepo,
		MFA:               mfaRepo,
		Tokens:            tokenRepo,
		Groups:            groupRepo,
		Governance:        governanceRepo,
		Gdpr:              gdprRepo,
		Audit:             auditRecorder,
		Outbox:            outboxStore,
		Presence:          presenceRecorder,
		SLAMetrics:        gdprSLAMetrics,
		Passwords:         passwordHasher,
		TOTP:              totpEngine,
		ErasureKeyManager: erasureKeyMgr,
		ExportCollectors:  exportCollectors,
		Logger:            logger,
		Now:               hooks.Clock,
	})
	if err != nil {
		return fmt.Errorf("initialize gdpr service: %w", err)
	}
	gdprSweeper, err := service.NewGdprSweeper(service.GdprSweeperDeps{
		Config:      cfg.GDPR,
		ReadDB:      pool,
		Transactor:  foundation.Transactor(),
		GdprService: gdprSvc,
		Gdpr:        gdprRepo,
		Sessions:    sessionRepo,
		Tokens:      tokenRepo,
		Groups:      groupRepo,
		Governance:  governanceRepo,
		SLAMetrics:  gdprSLAMetrics,
		Logger:      logger,
		Now:         hooks.Clock,
	})
	if err != nil {
		return fmt.Errorf("initialize gdpr sweeper: %w", err)
	}

	authzSvc, err := service.NewAuthorizationService(service.AuthorizationServiceDeps{
		Config:         cfg,
		ServiceVersion: buildInfo.Version,
		ReadDB:         pool,
		Users:          userRepo,
		Sessions:       sessionRepo,
		Groups:         groupRepo,
		Logger:         logger,
		Now:            hooks.Clock,
	})
	if err != nil {
		return fmt.Errorf("initialize authorization service: %w", err)
	}
	svcOpts, err := transport.AllServiceOptions(transport.ServiceSet{
		Auth:           authSvc,
		User:           userSvc,
		Group:          groupSvc,
		RoleGovernance: roleGovernanceSvc,
		EcoPolicy:      ecoPolicySvc,
		Gdpr:           gdprSvc,
		Authorization:  authzSvc,
	})
	if err != nil {
		return err
	}

	if presenceErr := authSvc.RefreshRolePresenceGauges(ctx); presenceErr != nil {
		logger.WarnContext(ctx, "initial role presence gauge sync failed", slog.String("error", presenceErr.Error()))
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

	grpcSrv, err := transport.NewGRPCServer(
		cfg,
		buildInfo,
		foundation,
		logger,
		rt,
		svcOpts...,
	)
	if err != nil {
		return fmt.Errorf("create grpc server: %w", err)
	}

	return runServeLifecycle(ctx, serveLifecycleConfig{
		Runtime:          rt,
		AdminServer:      adminSrv,
		GRPCServer:       grpcSrv,
		OutboxRelay:      relay,
		GdprSweeper:      gdprSweeper,
		DrainNATS:        nc.Drain,
		ShutdownTimeout:  cfg.Server.ShutdownTimeout,
		OutboxStreamName: cfg.Outbox.StreamName,
		Logger:           logger,
		OnReady:          hooks.OnReady,
	})
}

func openUpstreamClients(
	cfg svccfg.Config,
	serviceVersion string,
	rt *telemetry.Runtime,
	logger *slog.Logger,
) (service.CharacterOwnershipVerifier, []service.UserDataExportCollector, []*grpc.ClientConn, error) {
	tlsCfg := service.BuildClientTLSConfig(cfg.Upstreams, cfg.Server, cfg.Encryption)
	var conns []*grpc.ClientConn
	cleanup := func() {
		closeUpstreamConns(context.Background(), conns, logger)
	}

	var charVerifier service.CharacterOwnershipVerifier
	var collectors []service.UserDataExportCollector

	if target := strings.TrimSpace(cfg.Upstreams.CharacterRegistryTarget); target != "" {
		conn, err := service.DialGRPCClient(
			target,
			cfg.Service.Environment,
			serviceVersion,
			cfg.Upstreams.CharacterRegistryCallTimeout,
			tlsCfg,
			rt,
		)
		if err != nil {
			cleanup()
			return nil, nil, nil, fmt.Errorf("dial character-registry (%s): %w", target, err)
		}
		conns = append(conns, conn)

		charClient := characterv1.NewCharacterRegistryServiceClient(conn)
		verifier, err := service.NewCharacterRegistryOwnershipVerifier(charClient, cfg.Upstreams.CharacterRegistryCallTimeout)
		if err != nil {
			cleanup()
			return nil, nil, nil, err
		}
		charVerifier = verifier

		charCollector, err := service.NewCharacterRegistryExportCollector(charClient, cfg.Upstreams.ExportCollectorCallTimeout)
		if err != nil {
			cleanup()
			return nil, nil, nil, err
		}
		collectors = append(collectors, charCollector)
	} else {
		charVerifier = service.FailClosedCharacterOwnershipVerifier{}
	}

	if target := strings.TrimSpace(cfg.Upstreams.ChatServiceTarget); target != "" {
		conn, err := service.DialGRPCClient(
			target,
			cfg.Service.Environment,
			serviceVersion,
			cfg.Upstreams.ExportCollectorCallTimeout,
			tlsCfg,
			rt,
		)
		if err != nil {
			cleanup()
			return nil, nil, nil, fmt.Errorf("dial chat-service (%s): %w", target, err)
		}
		conns = append(conns, conn)

		chatCollector, err := service.NewChatServiceExportCollector(chatv1.NewChatServiceClient(conn), cfg.Upstreams.ExportCollectorCallTimeout)
		if err != nil {
			cleanup()
			return nil, nil, nil, err
		}
		collectors = append(collectors, chatCollector)
	}

	if target := strings.TrimSpace(cfg.Upstreams.WebsiteServiceTarget); target != "" {
		conn, err := service.DialGRPCClient(
			target,
			cfg.Service.Environment,
			serviceVersion,
			cfg.Upstreams.ExportCollectorCallTimeout,
			tlsCfg,
			rt,
		)
		if err != nil {
			cleanup()
			return nil, nil, nil, fmt.Errorf("dial website-service (%s): %w", target, err)
		}
		conns = append(conns, conn)

		webCollector, err := service.NewWebsiteServiceExportCollector(websitev1.NewWebsiteServiceClient(conn), cfg.Upstreams.ExportCollectorCallTimeout)
		if err != nil {
			cleanup()
			return nil, nil, nil, err
		}
		collectors = append(collectors, webCollector)
	}

	return charVerifier, collectors, conns, nil
}

func closeUpstreamConns(ctx context.Context, conns []*grpc.ClientConn, logger *slog.Logger) {
	for _, conn := range conns {
		if conn == nil {
			continue
		}
		if err := conn.Close(); err != nil && logger != nil {
			logger.WarnContext(ctx, "close upstream grpc client connection failed", slog.String("error", err.Error()))
		}
	}
}

type serveOutboxRelay interface {
	Start(ctx context.Context) error
	Shutdown(ctx context.Context) error
}

type serveGdprSweeper interface {
	Start(ctx context.Context)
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
	OutboxRelay      serveOutboxRelay
	GdprSweeper      serveGdprSweeper
	DrainNATS        func() error
	ShutdownTimeout  time.Duration
	OutboxStreamName string
	Logger           *slog.Logger
	OnReady          func(adminAddr, grpcAddr string)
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

	adminAddr := adminLn.Addr().String()
	grpcAddr := grpcLn.Addr().String()
	if lc.OnReady != nil {
		lc.OnReady(adminAddr, grpcAddr)
	}

	if lc.OutboxRelay != nil {
		if err := lc.OutboxRelay.Start(ctx); err != nil {
			return errors.Join(fmt.Errorf("start outbox relay: %w", err), grpcLn.Close(), adminLn.Close())
		}
	}
	if lc.GdprSweeper != nil {
		lc.GdprSweeper.Start(ctx)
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

	logger.InfoContext(ctx, "user-admin serving",
		slog.String("grpc_addr", grpcAddr),
		slog.String("admin_addr", adminAddr),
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

	// Ordered ADR-0018 Eco Modus graceful drain:
	// 1. Flip /readyz & gRPC Health to NOT_SERVING immediately.
	// 2. Drain in-flight gRPC RPCs.
	// 3. Stop periodic GDPR sweeper before final outbox flush.
	// 4. Flush and stop transactional outbox relay.
	// 5. Drain NATS connection.
	// 6. Shut down internal /healthz /readyz /metrics admin server.
	// 7. Wait for both server goroutines to finish before returning.
	if lc.Runtime != nil {
		lc.Runtime.MarkNotReady()
	}
	lc.GRPCServer.MarkNotServing()

	var shutdownErrs []error
	if err := lc.GRPCServer.Shutdown(drainCtx); err != nil {
		shutdownErrs = append(shutdownErrs, fmt.Errorf("grpc server shutdown: %w", err))
	}
	if lc.GdprSweeper != nil {
		if err := lc.GdprSweeper.Shutdown(drainCtx); err != nil {
			shutdownErrs = append(shutdownErrs, fmt.Errorf("gdpr sweeper shutdown: %w", err))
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
