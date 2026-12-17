// SPDX-License-Identifier: BSD-3-Clause

package config_test

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	sharedcfg "github.com/ladrost/princesspink/libs/config"
	svccfg "github.com/ladrost/princesspink/services/website-service/internal/config"
)

func mapLookup(values map[string]string) sharedcfg.LookupEnvFunc {
	return func(key string) (string, bool) {
		v, ok := values[key]
		return v, ok
	}
}

func baseLocalEnv(t *testing.T) (map[string]string, string) {
	t.Helper()
	secDir := t.TempDir()
	kekBuf := make([]byte, 64)
	if _, err := rand.Read(kekBuf); err != nil {
		t.Fatalf("rand.Read KEK: %v", err)
	}
	passBuf := make([]byte, 16)
	if _, err := rand.Read(passBuf); err != nil {
		t.Fatalf("rand.Read DB password: %v", err)
	}
	kekHex := hex.EncodeToString(kekBuf)
	passVal := hex.EncodeToString(passBuf)

	kekFile := filepath.Join(secDir, "kek-website")
	if err := os.WriteFile(kekFile, []byte(kekHex), 0o600); err != nil {
		t.Fatalf("write test KEK file: %v", err)
	}
	passFile := filepath.Join(secDir, "pg-pass")
	if err := os.WriteFile(passFile, []byte(passVal), 0o600); err != nil {
		t.Fatalf("write test DB password file: %v", err)
	}

	return map[string]string{
		"SERVICE_NAME":      "website-service",
		"SERVICE_NAMESPACE": "website",
		"ENVIRONMENT":       "local",
		"DB_HOST":           "127.0.0.1",
		"DB_PORT":           "5432",
		"DB_NAME":           "princesspink",
		"DB_USER":           "website_app",
		"DB_PASSWORD_FILE":  passFile,
		"WEBSITE_KEK_FILE":  kekFile,
	}, kekHex
}

func TestLoadLocalAndJobSubsets(t *testing.T) {
	t.Parallel()

	env, kekHex := baseLocalEnv(t)
	cfg, err := svccfg.Load(context.Background(), sharedcfg.WithLookupEnv(mapLookup(env)))
	if err != nil {
		t.Fatalf("Load(local) unexpected error: %v", err)
	}
	if cfg.Outbox.StreamName != svccfg.DefaultOutboxStreamName {
		t.Fatalf("Outbox.StreamName = %q, want %q", cfg.Outbox.StreamName, svccfg.DefaultOutboxStreamName)
	}
	if !cfg.Upstreams.AdminMFARequired() {
		t.Fatal("expected AdminMFARequired() default true")
	}
	if !cfg.GDPRConsumer.IsEnabled() {
		t.Fatal("expected GDPRConsumer.IsEnabled() default true")
	}

	// Ensure WEBSITE_KEK_FILE secret never appears in formatted output.
	if strings.Contains(cfg.Encryption.KEK.String(), kekHex) {
		t.Fatal("Encryption.KEK leaked raw key material in String()")
	}

	migEnv, _ := baseLocalEnv(t)
	migEnv["DB_USER"] = "website_migrator"
	if _, err := svccfg.LoadMigrate(context.Background(), sharedcfg.WithLookupEnv(mapLookup(migEnv))); err != nil {
		t.Fatalf("LoadMigrate(local) unexpected error: %v", err)
	}
	if _, err := svccfg.LoadBootstrap(context.Background(), sharedcfg.WithLookupEnv(mapLookup(env))); err != nil {
		t.Fatalf("LoadBootstrap(local) unexpected error: %v", err)
	}
}

func TestLoadCloudGuardrailsRejectInsecureSettings(t *testing.T) {
	t.Parallel()

	env, _ := baseLocalEnv(t)
	env["ENVIRONMENT"] = "prod"
	env["REQUIRE_ADMIN_MFA"] = "false"

	_, err := svccfg.Load(context.Background(), sharedcfg.WithLookupEnv(mapLookup(env)))
	if err == nil {
		t.Fatal("expected Load(prod) without mTLS/KEK_FILE/REQUIRE_ADMIN_MFA to fail")
	}
	if !errors.Is(err, sharedcfg.ErrInsecureCloudConfig) {
		t.Fatalf("expected wrapped ErrInsecureCloudConfig, got %v", err)
	}
}
