// SPDX-License-Identifier: BSD-3-Clause

//go:build integration

package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"
)

func e2eRandomHex(t *testing.T, n int) string {
	t.Helper()
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		t.Fatalf("rand.Read: %v", err)
	}
	return hex.EncodeToString(b)
}

func TestCLIIdempotentMigrateAndBootstrapContainers(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()

	superPass := e2eRandomHex(t, 16)
	migPass := e2eRandomHex(t, 16)
	appPass := e2eRandomHex(t, 16)
	kekHex := e2eRandomHex(t, 64)

	ctr, err := testcontainers.Run(
		ctx,
		"postgres:19-alpine",
		testcontainers.WithExposedPorts("5432/tcp"),
		testcontainers.WithEnv(map[string]string{
			"POSTGRES_DB":          "princesspink",
			"POSTGRES_USER":        "postgres",
			"POSTGRES_PASSWORD":    superPass,
			"POSTGRES_INITDB_ARGS": "--data-checksums --encoding=UTF8 --locale=C.UTF-8",
		}),
		testcontainers.WithCmd(
			"postgres",
			"-c", "io_method=worker",
			"-c", "io_min_workers=2",
			"-c", "io_max_workers=4",
		),
		testcontainers.WithWaitStrategy(
			wait.ForLog("database system is ready to accept connections").
				WithOccurrence(2).
				WithStartupTimeout(90*time.Second),
		),
	)
	if err != nil {
		t.Fatalf("start postgres:19-alpine container: %v", err)
	}
	t.Cleanup(func() {
		if termErr := testcontainers.TerminateContainer(ctr); termErr != nil {
			t.Logf("terminate postgres container: %v", termErr)
		}
	})

	host, err := ctr.Host(ctx)
	if err != nil {
		t.Fatalf("postgres host: %v", err)
	}
	mp, err := ctr.MappedPort(ctx, "5432/tcp")
	if err != nil {
		t.Fatalf("postgres mapped port: %v", err)
	}

	dsn := fmt.Sprintf("postgres://postgres:%s@%s:%s/princesspink?sslmode=disable", superPass, host, mp.Port())
	superPool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("pgxpool.New: %v", err)
	}
	defer superPool.Close()

	roleSQL := fmt.Sprintf(`
		CREATE ROLE website_migrator LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOINHERIT PASSWORD '%s';
		CREATE ROLE website_app      LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOINHERIT PASSWORD '%s';
		REVOKE ALL ON DATABASE princesspink FROM PUBLIC;
		GRANT CONNECT ON DATABASE princesspink TO website_migrator, website_app;
		CREATE SCHEMA IF NOT EXISTS website AUTHORIZATION website_migrator;
		REVOKE ALL ON SCHEMA website FROM PUBLIC;
		GRANT USAGE, CREATE ON SCHEMA website TO website_migrator;
		GRANT USAGE ON SCHEMA website TO website_app;
		ALTER ROLE website_migrator IN DATABASE princesspink SET search_path = website;
		ALTER ROLE website_app      IN DATABASE princesspink SET search_path = website;
		ALTER DEFAULT PRIVILEGES FOR ROLE website_migrator IN SCHEMA website REVOKE ALL ON TABLES FROM PUBLIC;
		ALTER DEFAULT PRIVILEGES FOR ROLE website_migrator IN SCHEMA website GRANT SELECT, INSERT, UPDATE, DELETE ON TABLES TO website_app;
	`, migPass, appPass)
	if _, err := superPool.Exec(ctx, roleSQL); err != nil {
		t.Fatalf("provision roles: %v", err)
	}

	secDir := t.TempDir()
	writeSecret := func(name, val string) string {
		p := filepath.Join(secDir, name)
		if writeErr := os.WriteFile(p, []byte(val), 0o600); writeErr != nil {
			t.Fatalf("write secret %s: %v", name, writeErr)
		}
		return p
	}
	kekFile := writeSecret("kek-website", kekHex)
	migPassFile := writeSecret("website-migrator-password", migPass)
	appPassFile := writeSecret("website-app-password", appPass)

	t.Setenv("SERVICE_NAME", "website-service")
	t.Setenv("SERVICE_NAMESPACE", "website")
	t.Setenv("ENVIRONMENT", "local")
	t.Setenv("DB_HOST", host)
	t.Setenv("DB_PORT", mp.Port())
	t.Setenv("DB_NAME", "princesspink")
	t.Setenv("DB_SSLMODE", "disable")
	t.Setenv("WEBSITE_KEK_FILE", kekFile)

	// Execute migrate twice as website_migrator.
	t.Setenv("DB_USER", "website_migrator")
	t.Setenv("DB_PASSWORD_FILE", migPassFile)

	var out bytes.Buffer
	if err := run(ctx, []string{"migrate"}, &out); err != nil {
		t.Fatalf("migrate(1): %v", err)
	}
	if !strings.Contains(out.String(), "applied=1") {
		t.Fatalf("unexpected migrate(1) output: %q", out.String())
	}
	out.Reset()
	if err := run(ctx, []string{"migrate"}, &out); err != nil {
		t.Fatalf("migrate(2): %v", err)
	}
	if !strings.Contains(out.String(), "applied=0") {
		t.Fatalf("unexpected migrate(2) output: %q", out.String())
	}

	// Execute bootstrap twice as website_app.
	t.Setenv("DB_USER", "website_app")
	t.Setenv("DB_PASSWORD_FILE", appPassFile)

	out.Reset()
	if err := run(ctx, []string{"bootstrap"}, &out); err != nil {
		t.Fatalf("bootstrap(1): %v", err)
	}
	if !strings.Contains(out.String(), "newly_created=4") {
		t.Fatalf("unexpected bootstrap(1) output: %q", out.String())
	}
	out.Reset()
	if err := run(ctx, []string{"bootstrap"}, &out); err != nil {
		t.Fatalf("bootstrap(2): %v", err)
	}
	if !strings.Contains(out.String(), "newly_created=0") {
		t.Fatalf("unexpected bootstrap(2) output: %q", out.String())
	}
}
