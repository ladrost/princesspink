// SPDX-License-Identifier: BSD-3-Clause

package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/status"

	sharedcfg "github.com/ladrost/princesspink/libs/config"
	sharedcrypto "github.com/ladrost/princesspink/libs/crypto"
	useradminv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/useradmin/v1"
	"github.com/ladrost/princesspink/libs/uuid"
	"github.com/ladrost/princesspink/services/user-admin/internal/repository"
)

func TestInitJWTKeyIdempotentAndRestricted(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	keyPath := filepath.Join(dir, "jwt-signing-key")

	var out bytes.Buffer
	if err := run(context.Background(), []string{"init-jwt-key", "--out=" + keyPath}, &out); err != nil {
		t.Fatalf("first init-jwt-key error: %v", err)
	}
	if !strings.Contains(out.String(), "initialized") {
		t.Fatalf("first init-jwt-key output = %q", out.String())
	}

	info, err := os.Stat(keyPath)
	if err != nil {
		t.Fatalf("stat generated key: %v", err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("key permissions = %o, want 0600", info.Mode().Perm())
	}
	firstBytes, err := os.ReadFile(keyPath)
	if err != nil {
		t.Fatalf("read generated key: %v", err)
	}
	if _, parseErr := sharedcrypto.ParseMLDSASignerPEM(firstBytes, "local-mldsa65-v1"); parseErr != nil {
		t.Fatalf("ParseMLDSASignerPEM(generated): %v", parseErr)
	}

	// Second invocation must be idempotent and leave existing key intact.
	out.Reset()
	if run2Err := run(context.Background(), []string{"init-jwt-key", "--out=" + keyPath}, &out); run2Err != nil {
		t.Fatalf("second init-jwt-key error: %v", run2Err)
	}
	if !strings.Contains(out.String(), "existing non-empty key preserved") {
		t.Fatalf("second init-jwt-key output = %q", out.String())
	}
	secondBytes, err := os.ReadFile(keyPath)
	if err != nil {
		t.Fatalf("read preserved key: %v", err)
	}
	if !bytes.Equal(firstBytes, secondBytes) {
		t.Fatal("second init-jwt-key overwrote existing key bytes")
	}
}

func TestVerifyHTTPProbes(t *testing.T) {
	t.Parallel()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/healthz" || r.URL.Path == "/readyz" {
			w.WriteHeader(http.StatusOK)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	addr := strings.TrimPrefix(srv.URL, "http://")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := verifyHTTPProbes(ctx, addr); err != nil {
		t.Fatalf("verifyHTTPProbes(200) error: %v", err)
	}

	failing := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/readyz" {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer failing.Close()
	if err := verifyHTTPProbes(ctx, strings.TrimPrefix(failing.URL, "http://")); err == nil {
		t.Fatal("verifyHTTPProbes(503) unexpectedly succeeded")
	}
}

func TestRunCommandValidation(t *testing.T) {
	t.Parallel()

	for _, args := range [][]string{
		nil,
		{"unknown"},
		{"init-jwt-key"},
		{"init-jwt-key", "--out=a", "extra"},
		{"verify"},
		{"verify", "extra"},
		{"verify", "--pg-password-file=/tmp/a"},
	} {
		var buf bytes.Buffer
		if err := run(context.Background(), args, &buf); err == nil {
			t.Fatalf("run(%v) expected error, got nil", args)
		}
	}
}

type fakeLocalRow struct {
	vals []any
	err  error
}

func (r fakeLocalRow) Scan(dest ...any) error {
	if r.err != nil {
		return r.err
	}
	for i := range r.vals {
		dv := reflect.ValueOf(dest[i]).Elem()
		sv := reflect.ValueOf(r.vals[i])
		dv.Set(sv)
	}
	return nil
}

type fakeLocalRows struct {
	data [][]any
	idx  int
}

func (r *fakeLocalRows) Close()                                       {}
func (r *fakeLocalRows) Err() error                                   { return nil }
func (r *fakeLocalRows) CommandTag() pgconn.CommandTag                { return pgconn.CommandTag{} }
func (r *fakeLocalRows) FieldDescriptions() []pgconn.FieldDescription { return nil }
func (r *fakeLocalRows) RawValues() [][]byte                          { return nil }
func (r *fakeLocalRows) Conn() *pgx.Conn                              { return nil }
func (r *fakeLocalRows) TypeMap() *pgtype.Map                         { return nil }
func (r *fakeLocalRows) Values() ([]any, error)                       { return r.data[r.idx-1], nil }
func (r *fakeLocalRows) Next() bool {
	if r.idx >= len(r.data) {
		return false
	}
	r.idx++
	return true
}
func (r *fakeLocalRows) Scan(dest ...any) error {
	return fakeLocalRow{vals: r.data[r.idx-1]}.Scan(dest...)
}

type fakeLocalDB struct {
	wrappedDEK []byte
	dekID      uuid.UUID
	privOK     bool
	adminRole  string
	adminStat  string
	auditCount int64
}

func (d *fakeLocalDB) Exec(context.Context, string, ...any) (pgconn.CommandTag, error) {
	return pgconn.CommandTag{}, nil
}

func (d *fakeLocalDB) Query(_ context.Context, sql string, _ ...any) (pgx.Rows, error) {
	switch {
	case strings.Contains(sql, "FROM user_admin.encryption_keys"):
		return &fakeLocalRows{data: [][]any{{int16(1), d.dekID, "HPKE_MLKEM1024_P384_AES256GCM", d.wrappedDEK, "AES_256_GCM", "ACTIVE"}}}, nil
	case strings.Contains(sql, "FROM information_schema.tables"):
		rows := make([][]any, 0, len(expectedTables))
		for _, tbl := range expectedTables {
			rows = append(rows, []any{tbl})
		}
		return &fakeLocalRows{data: rows}, nil
	case strings.Contains(sql, "FROM pg_trigger"):
		rows := make([][]any, 0, len(expectedTriggers))
		for _, trig := range expectedTriggers {
			rows = append(rows, []any{trig})
		}
		return &fakeLocalRows{data: rows}, nil
	default:
		return nil, fmt.Errorf("unexpected query: %s", sql)
	}
}

func (d *fakeLocalDB) QueryRow(_ context.Context, sql string, _ ...any) pgx.Row {
	switch {
	case strings.Contains(sql, "server_version_num"):
		uid, err := uuid.NewV7()
		if err != nil {
			return fakeLocalRow{err: err}
		}
		return fakeLocalRow{vals: []any{190001, "on", "worker", uid.String()}}
	case strings.Contains(sql, "has_table_privilege"):
		return fakeLocalRow{vals: []any{d.privOK}}
	case strings.Contains(sql, "FROM user_admin.system_state"):
		return fakeLocalRow{vals: []any{d.adminRole, d.adminStat}}
	case strings.Contains(sql, "FROM user_admin.audit_logs"):
		return fakeLocalRow{vals: []any{d.auditCount}}
	default:
		return fakeLocalRow{err: fmt.Errorf("unexpected queryRow: %s", sql)}
	}
}

type fakeHealthSvc struct {
	healthpb.UnimplementedHealthServer
}

func (fakeHealthSvc) Check(context.Context, *healthpb.HealthCheckRequest) (*healthpb.HealthCheckResponse, error) {
	return &healthpb.HealthCheckResponse{Status: healthpb.HealthCheckResponse_SERVING}, nil
}

type fakeGovSvc struct {
	useradminv1.UnimplementedRoleGovernanceServiceServer
}

func (fakeGovSvc) BootstrapSystemAdmin(context.Context, *useradminv1.BootstrapSystemAdminRequest) (*useradminv1.BootstrapSystemAdminResponse, error) {
	return nil, status.Error(codes.FailedPrecondition, "already sealed")
}

type fakeAuthSvc struct {
	useradminv1.UnimplementedAuthServiceServer
}

func (fakeAuthSvc) Register(context.Context, *useradminv1.RegisterRequest) (*useradminv1.RegisterResponse, error) {
	return nil, status.Error(codes.PermissionDenied, "privileged role rejected")
}

func TestVerifyPostgresSchemaAndGRPCGatesUnit(t *testing.T) {
	t.Parallel()

	const hexKEK = "00112233445566778899aabbccddeeff00112233445566778899aabbccddeeff" +
		"ffeeddccbbaa99887766554433221100ffeeddccbbaa99887766554433221100"
	kek, err := repository.DeriveKEK(sharedcfg.EncryptionConfig{
		KEK:           sharedcfg.NewSecret(hexKEK),
		AEADAlgorithm: sharedcfg.AEADAlgorithmAES256GCM,
		TLSRequirePQ:  true,
	})
	if err != nil {
		t.Fatalf("DeriveKEK: %v", err)
	}
	dek, err := sharedcrypto.GenerateDEK()
	if err != nil {
		t.Fatalf("GenerateDEK: %v", err)
	}
	defer sharedcrypto.ZeroBytes(dek)
	wrapped, err := sharedcrypto.WrapDEK(kek.PublicKey(), dek, []byte("princesspink:v1:user_admin.encryption_keys:v1"))
	if err != nil {
		t.Fatalf("WrapDEK: %v", err)
	}
	dekID, err := uuid.NewV7()
	if err != nil {
		t.Fatalf("NewV7: %v", err)
	}

	db := &fakeLocalDB{
		wrappedDEK: wrapped,
		dekID:      dekID,
		privOK:     true,
		adminRole:  "SYSTEM_ADMIN",
		adminStat:  "ACTIVE",
		auditCount: 1,
	}
	if schemaErr := verifyPostgresBaselineAndSchema(context.Background(), db, []byte(hexKEK)); schemaErr != nil {
		t.Fatalf("verifyPostgresBaselineAndSchema(valid) error: %v", schemaErr)
	}

	db.privOK = false
	if privErr := verifyPostgresBaselineAndSchema(context.Background(), db, []byte(hexKEK)); privErr == nil {
		t.Fatal("expected error when REVOKE check fails")
	}
	db.privOK = true
	db.adminStat = "BANNED"
	if statErr := verifyPostgresBaselineAndSchema(context.Background(), db, []byte(hexKEK)); statErr == nil {
		t.Fatal("expected error when sealed admin is not ACTIVE")
	}

	ln, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	srv := grpc.NewServer()
	healthpb.RegisterHealthServer(srv, fakeHealthSvc{})
	useradminv1.RegisterRoleGovernanceServiceServer(srv, fakeGovSvc{})
	useradminv1.RegisterAuthServiceServer(srv, fakeAuthSvc{})
	go func() {
		if srvErr := srv.Serve(ln); srvErr != nil && !errors.Is(srvErr, grpc.ErrServerStopped) {
			t.Logf("grpc.Serve: %v", srvErr)
		}
	}()
	t.Cleanup(srv.Stop)

	if gateErr := verifyGRPCAndSecurityGates(context.Background(), db, ln.Addr().String()); gateErr != nil {
		t.Fatalf("verifyGRPCAndSecurityGates(valid) error: %v", gateErr)
	}
	db.auditCount = 0
	if missingAuditErr := verifyGRPCAndSecurityGates(context.Background(), db, ln.Addr().String()); missingAuditErr == nil {
		t.Fatal("expected error when audit_logs count == 0")
	}

	// Cover readTrimmedSecretFile empty/missing errors and runVerify missing file error.
	dir := t.TempDir()
	emptyPath := filepath.Join(dir, "empty")
	if wErr := os.WriteFile(emptyPath, []byte("   \n"), 0o600); wErr != nil {
		t.Fatalf("WriteFile: %v", wErr)
	}
	if _, readErr := readTrimmedSecretFile(emptyPath); readErr == nil {
		t.Fatal("expected error on empty secret file")
	}
	var out bytes.Buffer
	if verErr := run(context.Background(), []string{"verify", "--pg-password-file=" + filepath.Join(dir, "missing"), "--kek-file=" + emptyPath}, &out); verErr == nil {
		t.Fatal("expected runVerify missing password file error")
	}
}
