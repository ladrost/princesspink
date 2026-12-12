// SPDX-License-Identifier: BSD-3-Clause

package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/status"

	sharedcfg "github.com/ladrost/princesspink/libs/config"
	sharedcrypto "github.com/ladrost/princesspink/libs/crypto"
	useradminv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/useradmin/v1"
	"github.com/ladrost/princesspink/services/user-admin/internal/repository"
)

var expectedTables = []string{
	"audit_logs",
	"eco_mode_policies",
	"email_change_tokens",
	"email_verification_tokens",
	"encryption_keys",
	"gdpr_export_artifacts",
	"gdpr_recipient_acknowledgments",
	"gdpr_requests",
	"gm_promotion_requests",
	"group_invitations",
	"group_memberships",
	"groups",
	"mfa_credentials",
	"mfa_recovery_codes",
	"outbox_events",
	"password_reset_tokens",
	"schema_migrations",
	"sessions",
	"system_state",
	"user_bans",
	"user_consents",
	"user_erasure_keys",
	"users",
}

var expectedTriggers = []string{
	"trg_group_memberships_reject_non_gameplay_roles",
	"trg_system_state_seal_bootstrap",
	"trg_user_erasure_keys_seal_shredded",
	"trg_users_seal_deleted_tombstone",
	"trg_users_seal_system_admin_role",
}

func main() {
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()

	if err := run(ctx, os.Args[1:], os.Stdout); err != nil {
		if _, wErr := fmt.Fprintf(os.Stderr, "localsetup: %v\n", err); wErr != nil {
			os.Exit(1)
		}
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, stdout io.Writer) error {
	if len(args) == 0 {
		return errors.New("subcommand required (expected 'init-jwt-key' or 'verify')")
	}
	switch args[0] {
	case "init-jwt-key":
		return runInitJWTKey(args[1:], stdout)
	case "verify":
		return runVerify(ctx, args[1:], stdout)
	default:
		return fmt.Errorf("unknown subcommand %q (expected 'init-jwt-key' or 'verify')", args[0])
	}
}

func runInitJWTKey(args []string, stdout io.Writer) (err error) {
	fs := flag.NewFlagSet("init-jwt-key", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	var outPath string
	var keyID string
	fs.StringVar(&outPath, "out", "", "Destination file path for mode 0600 local ML-DSA-65 PEM signing key")
	fs.StringVar(&keyID, "kid", "local-mldsa65-v1", "Key identifier attached to generated local ML-DSA-65 signer")
	if parseErr := fs.Parse(args); parseErr != nil {
		return fmt.Errorf("parse init-jwt-key flags: %w", parseErr)
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("unexpected positional arguments: %v", fs.Args())
	}
	cleanOut := filepath.Clean(strings.TrimSpace(outPath))
	if cleanOut == "" || cleanOut == "." {
		return errors.New("--out path is required")
	}

	if info, statErr := os.Stat(cleanOut); statErr == nil && info.Size() > 0 {
		if chmodErr := os.Chmod(cleanOut, 0o600); chmodErr != nil {
			return fmt.Errorf("enforce 0600 permissions on %s: %w", cleanOut, chmodErr)
		}
		_, printErr := fmt.Fprintln(stdout, "jwt-signing-key: existing non-empty key preserved")
		return printErr
	}

	signer, err := sharedcrypto.GenerateMLDSASigner(sharedcrypto.SigAlgMLDSA65, strings.TrimSpace(keyID))
	if err != nil {
		return fmt.Errorf("generate local ML-DSA-65 JWT signer: %w", err)
	}
	pemBytes, err := signer.MarshalPEM()
	if err != nil {
		return fmt.Errorf("marshal local ML-DSA-65 JWT signer PEM: %w", err)
	}
	defer sharedcrypto.ZeroBytes(pemBytes)

	dir := filepath.Dir(cleanOut)
	if mkErr := os.MkdirAll(dir, 0o700); mkErr != nil {
		return fmt.Errorf("ensure secret directory %s: %w", dir, mkErr)
	}
	tmp, err := os.CreateTemp(dir, ".jwt-signing-key-*")
	if err != nil {
		return fmt.Errorf("create temp file for %s: %w", cleanOut, err)
	}
	tmpName := tmp.Name()
	cleanupTmp := true
	defer func() {
		if cleanupTmp {
			if rmErr := os.Remove(tmpName); rmErr != nil && !errors.Is(rmErr, os.ErrNotExist) {
				err = errors.Join(err, fmt.Errorf("remove temp key file %s: %w", tmpName, rmErr))
			}
		}
	}()
	if chmodErr := tmp.Chmod(0o600); chmodErr != nil {
		return errors.Join(fmt.Errorf("chmod temp key file: %w", chmodErr), tmp.Close())
	}
	if _, wErr := tmp.Write(pemBytes); wErr != nil {
		return errors.Join(fmt.Errorf("write temp key file: %w", wErr), tmp.Close())
	}
	if syncErr := tmp.Sync(); syncErr != nil {
		return errors.Join(fmt.Errorf("fsync temp key file: %w", syncErr), tmp.Close())
	}
	if closeErr := tmp.Close(); closeErr != nil {
		return fmt.Errorf("close temp key file: %w", closeErr)
	}
	if renErr := os.Rename(tmpName, cleanOut); renErr != nil {
		return fmt.Errorf("install key file %s: %w", cleanOut, renErr)
	}
	cleanupTmp = false
	if chmodErr := os.Chmod(cleanOut, 0o600); chmodErr != nil {
		return fmt.Errorf("enforce 0600 permissions on %s: %w", cleanOut, chmodErr)
	}

	_, err = fmt.Fprintln(stdout, "jwt-signing-key: initialized mode 0600 local ML-DSA-65 PEM")
	return err
}

type verifyOptions struct {
	PGHost     string
	PGPort     int
	PGDatabase string
	PGUser     string
	PGPassFile string
	KEKFile    string
	AdminAddr  string
	GRPCAddr   string
}

func runVerify(ctx context.Context, args []string, stdout io.Writer) error {
	fs := flag.NewFlagSet("verify", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	var opts verifyOptions
	fs.StringVar(&opts.PGHost, "pg-host", "127.0.0.1", "PostgreSQL 19+ host")
	fs.IntVar(&opts.PGPort, "pg-port", 5432, "PostgreSQL 19+ port")
	fs.StringVar(&opts.PGDatabase, "pg-db", "princesspink", "PostgreSQL database name")
	fs.StringVar(&opts.PGUser, "pg-user", "user_admin_app", "PostgreSQL runtime app role")
	fs.StringVar(&opts.PGPassFile, "pg-password-file", "", "Path to user_admin_app password file")
	fs.StringVar(&opts.KEKFile, "kek-file", "", "Path to USER_ADMIN_KEK_FILE")
	fs.StringVar(&opts.AdminAddr, "admin-addr", "127.0.0.1:9090", "user-admin HTTP admin host:port")
	fs.StringVar(&opts.GRPCAddr, "grpc-addr", "127.0.0.1:50051", "user-admin gRPC host:port")
	if err := fs.Parse(args); err != nil {
		return fmt.Errorf("parse verify flags: %w", err)
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("unexpected positional arguments: %v", fs.Args())
	}
	if strings.TrimSpace(opts.PGPassFile) == "" || strings.TrimSpace(opts.KEKFile) == "" {
		return errors.New("--pg-password-file and --kek-file are required")
	}

	passBytes, err := readTrimmedSecretFile(opts.PGPassFile)
	if err != nil {
		return fmt.Errorf("read pg password file: %w", err)
	}
	kekBytes, err := readTrimmedSecretFile(opts.KEKFile)
	if err != nil {
		return fmt.Errorf("read KEK file: %w", err)
	}

	pool, err := repository.NewPool(
		ctx,
		sharedcfg.PostgresConfig{
			Host:              opts.PGHost,
			Port:              opts.PGPort,
			Database:          opts.PGDatabase,
			User:              opts.PGUser,
			Password:          sharedcfg.NewSecret(string(passBytes)),
			SSLMode:           "disable",
			AuthMode:          "password",
			IOMethod:          "worker",
			IOMinWorkers:      2,
			IOMaxWorkers:      4,
			MinConns:          0,
			MaxConns:          4,
			MaxConnLifetime:   2 * time.Minute,
			MaxConnIdleTime:   30 * time.Second,
			HealthCheckPeriod: 15 * time.Second,
			ConnectTimeout:    10 * time.Second,
			TLSMinVersion:     "1.3",
		},
		sharedcfg.EnvironmentLocal,
		sharedcfg.EncryptionConfig{AEADAlgorithm: sharedcfg.AEADAlgorithmAES256GCM, TLSRequirePQ: true},
	)
	sharedcrypto.ZeroBytes(passBytes)
	if err != nil {
		return fmt.Errorf("connect PostgreSQL as %s: %w", opts.PGUser, err)
	}
	defer pool.Close()

	if verifyErr := verifyPostgresBaselineAndSchema(ctx, pool, kekBytes); verifyErr != nil {
		return verifyErr
	}
	sharedcrypto.ZeroBytes(kekBytes)
	if _, printErr := fmt.Fprintln(stdout, "[setup-verify] OK: PostgreSQL 19+ baseline, data_checksums=on, 23 tables, GDPR triggers/REVOKE grants, active encryption_keys & sealed system_state"); printErr != nil {
		return printErr
	}

	if httpErr := verifyHTTPProbes(ctx, opts.AdminAddr); httpErr != nil {
		return httpErr
	}
	if _, printErr := fmt.Fprintf(stdout, "[setup-verify] OK: %s/healthz and /readyz returned 200 OK\n", opts.AdminAddr); printErr != nil {
		return printErr
	}

	if grpcErr := verifyGRPCAndSecurityGates(ctx, pool, opts.GRPCAddr); grpcErr != nil {
		return grpcErr
	}
	_, err = fmt.Fprintf(stdout, "[setup-verify] OK: gRPC SERVING, BootstrapSystemAdmin replay rejected, REGISTRATION_PRIVILEGE_REJECTED verified in audit_logs\n")
	return err
}

func verifyPostgresBaselineAndSchema(ctx context.Context, pool *pgxpool.Pool, rawKEK []byte) error {
	baseline, err := repository.VerifyPostgresBaseline(ctx, pool)
	if err != nil {
		return fmt.Errorf("verify PG 19+ baseline: %w", err)
	}
	if baseline.ServerVersionNum < repository.MinPostgresVersionNum || baseline.DataChecksums != "on" {
		return fmt.Errorf("unexpected PG baseline: %+v", baseline)
	}

	// Verify active encryption_keys and unwrap schema DEK with USER_ADMIN_KEK_FILE.
	derivedKEK, err := repository.DeriveKEK(sharedcfg.EncryptionConfig{
		KEK:           sharedcfg.NewSecret(string(rawKEK)),
		AEADAlgorithm: sharedcfg.AEADAlgorithmAES256GCM,
		TLSRequirePQ:  true,
	})
	if err != nil {
		return fmt.Errorf("derive user-admin KEK: %w", err)
	}
	ring, err := repository.LoadKeyRing(ctx, pool, derivedKEK)
	if err != nil {
		return fmt.Errorf("verify active user_admin.encryption_keys: %w", err)
	}
	ring.Zeroize()

	// Verify all 23 user_admin.* tables exist.
	tableRows, err := pool.Query(ctx, `
		SELECT table_name
		FROM information_schema.tables
		WHERE table_schema = 'user_admin' AND table_type = 'BASE TABLE'
		ORDER BY table_name ASC
	`)
	if err != nil {
		return fmt.Errorf("list user_admin tables: %w", err)
	}
	defer tableRows.Close()
	var actualTables []string
	for tableRows.Next() {
		var name string
		if scanErr := tableRows.Scan(&name); scanErr != nil {
			return fmt.Errorf("scan table_name: %w", scanErr)
		}
		actualTables = append(actualTables, name)
	}
	if rowsErr := tableRows.Err(); rowsErr != nil {
		return fmt.Errorf("iterate user_admin tables: %w", rowsErr)
	}
	if !slices.Equal(actualTables, expectedTables) {
		return fmt.Errorf("user_admin tables mismatch: got %v, want %v", actualTables, expectedTables)
	}

	// Verify all 5 immutability & RBAC guard triggers exist.
	trigRows, err := pool.Query(ctx, `
		SELECT DISTINCT t.tgname
		FROM pg_trigger t
		JOIN pg_class c ON c.oid = t.tgrelid
		JOIN pg_namespace n ON n.oid = c.relnamespace
		WHERE n.nspname = 'user_admin'
		  AND NOT t.tgisinternal
		ORDER BY t.tgname ASC
	`)
	if err != nil {
		return fmt.Errorf("list user_admin triggers: %w", err)
	}
	defer trigRows.Close()
	var actualTriggers []string
	for trigRows.Next() {
		var name string
		if scanErr := trigRows.Scan(&name); scanErr != nil {
			return fmt.Errorf("scan tgname: %w", scanErr)
		}
		actualTriggers = append(actualTriggers, name)
	}
	if rowsErr := trigRows.Err(); rowsErr != nil {
		return fmt.Errorf("iterate triggers: %w", rowsErr)
	}
	for _, wantTrig := range expectedTriggers {
		if !slices.Contains(actualTriggers, wantTrig) {
			return fmt.Errorf("missing trigger %q in user_admin (found %v)", wantTrig, actualTriggers)
		}
	}

	// Verify least-privilege REVOKE rules on user_admin_app and PUBLIC.
	var privOK bool
	if err := pool.QueryRow(ctx, `
		SELECT
			NOT has_table_privilege('user_admin_app', 'user_admin.schema_migrations', 'INSERT') AND
			NOT has_table_privilege('user_admin_app', 'user_admin.schema_migrations', 'UPDATE') AND
			NOT has_table_privilege('user_admin_app', 'user_admin.schema_migrations', 'DELETE') AND
			NOT has_table_privilege('user_admin_app', 'user_admin.audit_logs', 'UPDATE') AND
			NOT has_table_privilege('user_admin_app', 'user_admin.audit_logs', 'DELETE') AND
			NOT has_table_privilege('user_admin_app', 'user_admin.user_consents', 'UPDATE') AND
			NOT has_table_privilege('user_admin_app', 'user_admin.user_consents', 'DELETE') AND
			NOT has_table_privilege('user_admin_app', 'user_admin.system_state', 'DELETE') AND
			NOT has_table_privilege('user_admin_app', 'user_admin.user_bans', 'DELETE') AND
			NOT has_table_privilege('user_admin_app', 'user_admin.encryption_keys', 'DELETE') AND
			NOT has_table_privilege('user_admin_app', 'user_admin.user_erasure_keys', 'DELETE') AND
			NOT has_table_privilege('user_admin_app', 'user_admin.gdpr_requests', 'DELETE') AND
			NOT has_table_privilege('public', 'user_admin.users', 'SELECT')
	`).Scan(&privOK); err != nil {
		return fmt.Errorf("verify REVOKE grants: %w", err)
	}
	if !privOK {
		return errors.New("least-privilege REVOKE hardening check failed on user_admin_app or PUBLIC")
	}

	// Verify singleton user_admin.system_state is sealed to an active SYSTEM_ADMIN.
	var (
		adminRole   string
		adminStatus string
	)
	if err := pool.QueryRow(ctx, `
		SELECT u.role, u.status
		FROM user_admin.system_state s
		JOIN user_admin.users u ON u.id = s.initial_system_admin_id
		WHERE s.id = 1
		  AND s.bootstrap_completed_at IS NOT NULL
	`).Scan(&adminRole, &adminStatus); err != nil {
		return fmt.Errorf("verify sealed user_admin.system_state: %w", err)
	}
	if adminRole != "SYSTEM_ADMIN" || adminStatus != "ACTIVE" {
		return fmt.Errorf("sealed initial system admin unexpected state: role=%s status=%s", adminRole, adminStatus)
	}
	return nil
}

func verifyHTTPProbes(ctx context.Context, adminAddr string) error {
	host, portStr, err := net.SplitHostPort(strings.TrimSpace(adminAddr))
	if err != nil || host == "" {
		return fmt.Errorf("invalid admin address %q: %w", adminAddr, err)
	}
	port, err := strconv.Atoi(portStr)
	if err != nil || port < 1 || port > 65535 {
		return fmt.Errorf("invalid admin port in %q", adminAddr)
	}
	client := &http.Client{Timeout: 5 * time.Second}
	defer client.CloseIdleConnections()

	for _, path := range []string{"/healthz", "/readyz"} {
		target := "http://" + net.JoinHostPort(host, strconv.Itoa(port)) + path
		req, reqErr := http.NewRequestWithContext(ctx, http.MethodGet, target, http.NoBody)
		if reqErr != nil {
			return fmt.Errorf("build probe request %s: %w", target, reqErr)
		}
		resp, doErr := client.Do(req)
		if doErr != nil {
			return fmt.Errorf("GET %s: %w", target, doErr)
		}
		if _, drainErr := io.Copy(io.Discard, resp.Body); drainErr != nil {
			return errors.Join(fmt.Errorf("drain %s body: %w", target, drainErr), resp.Body.Close())
		}
		if closeErr := resp.Body.Close(); closeErr != nil {
			return fmt.Errorf("close %s body: %w", target, closeErr)
		}
		if resp.StatusCode != http.StatusOK {
			return fmt.Errorf("GET %s returned status %d, want 200", target, resp.StatusCode)
		}
	}
	return nil
}

func verifyGRPCAndSecurityGates(ctx context.Context, pool *pgxpool.Pool, grpcAddr string) (err error) {
	conn, err := grpc.NewClient(grpcAddr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		return fmt.Errorf("connect gRPC %s: %w", grpcAddr, err)
	}
	defer func() {
		if closeErr := conn.Close(); closeErr != nil && err == nil {
			err = fmt.Errorf("close gRPC connection: %w", closeErr)
		}
	}()

	hc, err := healthpb.NewHealthClient(conn).Check(ctx, &healthpb.HealthCheckRequest{})
	if err != nil {
		return fmt.Errorf("grpc.health.v1.Health/Check: %w", err)
	}
	if hc.GetStatus() != healthpb.HealthCheckResponse_SERVING {
		return fmt.Errorf("grpc.health.v1.Health/Check = %s, want SERVING", hc.GetStatus())
	}

	govClient := useradminv1.NewRoleGovernanceServiceClient(conn)
	if _, replayErr := govClient.BootstrapSystemAdmin(ctx, &useradminv1.BootstrapSystemAdminRequest{
		Email:                 "verify-replay@princesspink.invalid",
		Password:              "VerifyReplayNotAllowed!2026",
		DisplayName:           "Replay Probe",
		ForcePasswordRotation: true,
		Environment:           "local",
	}); status.Code(replayErr) != codes.FailedPrecondition {
		return fmt.Errorf("BootstrapSystemAdmin replay status = %w, want FailedPrecondition", replayErr)
	}

	authClient := useradminv1.NewAuthServiceClient(conn)
	digest := strings.Repeat("aa", 48)
	if _, privErr := authClient.Register(ctx, &useradminv1.RegisterRequest{
		Email:                      "verify-priv@princesspink.invalid",
		Password:                   "VerifyPrivNotAllowed!2026",
		DisplayName:                "Priv Probe",
		RegistrationRole:           useradminv1.RegistrationRole(3),
		PrivacyPolicyVersion:       new("2026.12-v1"),
		PrivacyPolicyContentSha384: new(digest),
		AgeThresholdAttested:       new(true),
	}); status.Code(privErr) != codes.PermissionDenied {
		return fmt.Errorf("tampered Register status = %w, want PermissionDenied", privErr)
	}

	for _, action := range []string{"BOOTSTRAP_REPLAY_REJECTED", "REGISTRATION_PRIVILEGE_REJECTED"} {
		var count int64
		if qErr := pool.QueryRow(ctx, `
			SELECT COUNT(*) FROM user_admin.audit_logs WHERE action = $1
		`, action).Scan(&count); qErr != nil {
			return fmt.Errorf("query audit_logs(%s): %w", action, qErr)
		}
		if count == 0 {
			return fmt.Errorf("expected audit action %q to be persisted in user_admin.audit_logs", action)
		}
	}
	return nil
}

func readTrimmedSecretFile(path string) ([]byte, error) {
	raw, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		return nil, err
	}
	trimmed := strings.TrimSpace(string(raw))
	sharedcrypto.ZeroBytes(raw)
	if trimmed == "" {
		return nil, fmt.Errorf("secret file %s is empty", path)
	}
	return []byte(trimmed), nil
}
