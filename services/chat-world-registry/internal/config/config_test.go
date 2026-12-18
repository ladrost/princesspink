// SPDX-License-Identifier: BSD-3-Clause

package config_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	sharedcfg "github.com/ladrost/princesspink/libs/config"
	svccfg "github.com/ladrost/princesspink/services/chat-world-registry/internal/config"
)

func writeTempSecret(t *testing.T, dir, name, val string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(val+"\n"), 0o600); err != nil {
		t.Fatalf("write secret %s: %v", name, err)
	}
	return p
}

func TestConfigLoadAndValidation(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	kekPath := writeTempSecret(t, tmpDir, "chat-kek", "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef")

	env := map[string]string{
		"SERVICE_NAME":            "chat-world-registry",
		"SERVICE_NAMESPACE":       "chat",
		"ENVIRONMENT":             "local",
		"DB_HOST":                 "127.0.0.1",
		"DB_PORT":                 "5432",
		"DB_NAME":                 "princesspink",
		"DB_USER":                 "chat_world_registry_app",
		"DB_PASSWORD":             "local-synthetic-pass",
		"CHAT_KEK_FILE":           kekPath,
		"NATS_URL":                "nats://127.0.0.1:4222",
		"USER_ADMIN_GRPC_TARGET":  "127.0.0.1:50051",
		"OUTBOX_POLL_INTERVAL":    "250ms",
		"OUTBOX_BATCH_SIZE":       "50",
		"OUTBOX_PUBLISH_TIMEOUT":  "4s",
		"OUTBOX_STREAM_NAME":      "CHAT_WORLD",
		"USER_ADMIN_CALL_TIMEOUT": "4s",
		"REQUIRE_ADMIN_MFA":       "true",
		"SERVER_GRPC_PORT":        "50051",
		"SERVER_ADMIN_PORT":       "9090",
	}

	cfg, err := svccfg.Load(t.Context(), sharedcfg.WithLookupEnv(func(k string) (string, bool) {
		v, ok := env[k]
		return v, ok
	}))
	if err != nil {
		t.Fatalf("Load() unexpected error: %v", err)
	}
	if cfg.Outbox.StreamName != "CHAT_WORLD" || cfg.Outbox.BatchSize != 50 {
		t.Fatalf("unexpected outbox config: %+v", cfg.Outbox)
	}
	if !cfg.Upstreams.AdminMFARequired() {
		t.Fatal("expected AdminMFARequired() == true")
	}

	migCfg, err := svccfg.LoadMigrate(t.Context(), sharedcfg.WithLookupEnv(func(k string) (string, bool) {
		v, ok := env[k]
		return v, ok
	}))
	if err != nil {
		t.Fatalf("LoadMigrate() unexpected error: %v", err)
	}
	if migCfg.Encryption.KEK.IsEmpty() {
		t.Fatal("expected migrate CHAT_KEK_FILE secret to load")
	}

	bootCfg, err := svccfg.LoadBootstrap(t.Context(), sharedcfg.WithLookupEnv(func(k string) (string, bool) {
		v, ok := env[k]
		return v, ok
	}))
	if err != nil {
		t.Fatalf("LoadBootstrap() unexpected error: %v", err)
	}
	if !bootCfg.TLSRequirePQ {
		t.Fatal("expected bootstrap TLSRequirePQ default true")
	}
}

func TestConfigSubValidators(t *testing.T) {
	t.Parallel()

	badOutbox := svccfg.OutboxConfig{
		PollInterval:   0,
		BatchSize:      2000,
		PublishTimeout: -1 * time.Second,
		StreamName:     " ",
	}
	if err := badOutbox.Validate(); !errors.Is(err, sharedcfg.ErrInvalidValue) {
		t.Fatalf("OutboxConfig.Validate() err = %v, want ErrInvalidValue", err)
	}

	badUpstreams := svccfg.UpstreamClientsConfig{
		CallTimeout:       0,
		ClientTLSCertFile: "bad\x00path",
	}
	if err := badUpstreams.Validate(); !errors.Is(err, sharedcfg.ErrInvalidValue) {
		t.Fatalf("UpstreamClientsConfig.Validate() err = %v, want ErrInvalidValue", err)
	}

	mfaOff := false
	cloudUpstreams := svccfg.UpstreamClientsConfig{
		CallTimeout:     5 * time.Second,
		RequireAdminMFA: &mfaOff,
	}
	if err := cloudUpstreams.ValidateForEnvironment(sharedcfg.EnvironmentProd); err == nil {
		t.Fatal("expected cloud validation failure for missing USER_ADMIN_GRPC_TARGET and REQUIRE_ADMIN_MFA=false")
	} else if !errors.Is(err, sharedcfg.ErrMissingRequired) || !errors.Is(err, sharedcfg.ErrInsecureCloudConfig) {
		t.Fatalf("unexpected cloud error set: %v", err)
	}
	if err := cloudUpstreams.ValidateForEnvironment(sharedcfg.EnvironmentLocal); err != nil {
		t.Fatalf("local environment unexpectedly rejected upstream config: %v", err)
	}
}
