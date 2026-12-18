// SPDX-License-Identifier: BSD-3-Clause

//go:build integration

package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net"
	"net/url"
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

type cliE2EEnv struct {
	pgHost      string
	pgPort      string
	kekFile     string
	migPassFile string
	appPassFile string
}

func startE2EPostgres(ctx context.Context, t *testing.T, migPass, appPass string) (string, string) {
	t.Helper()
	superPass := e2eRandomHex(t, 16)
	pgEnv := map[string]string{
		"POSTGRES_DB":          "princesspink",
		"POSTGRES_USER":        "postgres",
		"POSTGRES_PASSWORD":    superPass,
		"POSTGRES_INITDB_ARGS": "--data-checksums --encoding=UTF8 --locale=C.UTF-8",
	}
	pgCmd := []string{"postgres", "-c", "io_method=worker", "-c", "io_min_workers=2", "-c", "io_max_workers=4"}
	pgReady := wait.ForLog("database system is ready to accept connections").WithOccurrence(2).WithStartupTimeout(90 * time.Second)

	ctr, err := testcontainers.Run(
		ctx,
		"postgres:19-alpine",
		testcontainers.WithExposedPorts("5432/tcp"),
		testcontainers.WithEnv(pgEnv),
		testcontainers.WithCmd(pgCmd...),
		testcontainers.WithWaitStrategy(pgReady),
	)
	if err != nil {
		t.Fatalf("start postgres:19-alpine: %v", err)
	}
	testcontainers.CleanupContainer(t, ctr)

	host, err := ctr.Host(ctx)
	if err != nil {
		t.Fatalf("resolve postgres host: %v", err)
	}
	mp, err := ctr.MappedPort(ctx, "5432/tcp")
	if err != nil {
		t.Fatalf("resolve postgres port: %v", err)
	}

	dsnURL := url.URL{
		Scheme:   "postgres",
		User:     url.UserPassword("postgres", superPass),
		Host:     net.JoinHostPort(host, mp.Port()),
		Path:     "/princesspink",
		RawQuery: "sslmode=disable",
	}
	pool, err := pgxpool.New(ctx, dsnURL.String())
	if err != nil {
		t.Fatalf("open superuser pool: %v", err)
	}
	defer pool.Close()

	for _, stmt := range []string{
		fmt.Sprintf(`CREATE ROLE chat_migrator LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOINHERIT PASSWORD '%s'`, migPass),
		fmt.Sprintf(`CREATE ROLE chat_world_registry_app LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOINHERIT PASSWORD '%s'`, appPass),
		`REVOKE ALL ON DATABASE princesspink FROM PUBLIC`,
		`GRANT CONNECT ON DATABASE princesspink TO chat_migrator, chat_world_registry_app`,
		`CREATE SCHEMA IF NOT EXISTS chat AUTHORIZATION chat_migrator`,
		`REVOKE ALL ON SCHEMA chat FROM PUBLIC`,
		`GRANT USAGE, CREATE ON SCHEMA chat TO chat_migrator`,
		`GRANT USAGE ON SCHEMA chat TO chat_world_registry_app`,
		`ALTER ROLE chat_migrator IN DATABASE princesspink SET search_path = chat`,
		`ALTER ROLE chat_world_registry_app IN DATABASE princesspink SET search_path = chat`,
	} {
		if _, execErr := pool.Exec(ctx, stmt); execErr != nil {
			t.Fatalf("provision role DDL (%s): %v", stmt, execErr)
		}
	}
	return host, mp.Port()
}

func writeSecretFiles(t *testing.T, entries map[string]string) map[string]string {
	t.Helper()
	dir := t.TempDir()
	paths := make(map[string]string, len(entries))
	for name, val := range entries {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(val), 0o600); err != nil {
			t.Fatalf("write secret %s: %v", name, err)
		}
		paths[name] = p
	}
	return paths
}

func (e cliE2EEnv) applyCommonEnv(t *testing.T) {
	t.Helper()
	for k, v := range map[string]string{
		"SERVICE_NAME":      "chat-world-registry",
		"SERVICE_NAMESPACE": "chat",
		"ENVIRONMENT":       "local",
		"DB_HOST":           e.pgHost,
		"DB_PORT":           e.pgPort,
		"DB_NAME":           "princesspink",
		"DB_SSLMODE":        "disable",
		"CHAT_KEK_FILE":     e.kekFile,
	} {
		t.Setenv(k, v)
	}
}

func TestCLIIdempotentMigrateAndBootstrapContainers(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()

	migPass := e2eRandomHex(t, 16)
	appPass := e2eRandomHex(t, 16)
	host, port := startE2EPostgres(ctx, t, migPass, appPass)

	secretPaths := writeSecretFiles(t, map[string]string{
		"kek":      e2eRandomHex(t, 64),
		"migrator": migPass,
		"app":      appPass,
	})
	env := cliE2EEnv{
		pgHost:      host,
		pgPort:      port,
		kekFile:     secretPaths["kek"],
		migPassFile: secretPaths["migrator"],
		appPassFile: secretPaths["app"],
	}
	env.applyCommonEnv(t)

	steps := []struct {
		name     string
		user     string
		passFile string
		subcmd   string
		want     string
	}{
		{name: "migrate_initial", user: "chat_migrator", passFile: env.migPassFile, subcmd: "migrate", want: "applied=1"},
		{name: "migrate_repeat", user: "chat_migrator", passFile: env.migPassFile, subcmd: "migrate", want: "applied=0"},
		{name: "bootstrap_initial", user: "chat_world_registry_app", passFile: env.appPassFile, subcmd: "bootstrap", want: "newly_created=5"},
		{name: "bootstrap_repeat", user: "chat_world_registry_app", passFile: env.appPassFile, subcmd: "bootstrap", want: "newly_created=0"},
	}

	for _, step := range steps {
		t.Run(step.name, func(t *testing.T) {
			t.Setenv("DB_USER", step.user)
			t.Setenv("DB_PASSWORD_FILE", step.passFile)
			var buf bytes.Buffer
			if err := run(ctx, []string{step.subcmd}, &buf); err != nil {
				t.Fatalf("run(%s) error: %v", step.subcmd, err)
			}
			if !strings.Contains(buf.String(), step.want) {
				t.Fatalf("%s output %q missing %q", step.subcmd, buf.String(), step.want)
			}
		})
	}
}
