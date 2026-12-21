// SPDX-License-Identifier: BSD-3-Clause

package config

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	sharedcfg "github.com/ladrost/princesspink/libs/config"
)

func TestLoadValidLocalAndDistinctKEKFiles(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	regKEKPath := filepath.Join(tmpDir, "kek-character-registry")
	gametesKEKPath := filepath.Join(tmpDir, "kek-sqlite-gametes")
	pgPassPath := filepath.Join(tmpDir, "pg-pass")
	if err := os.WriteFile(regKEKPath, []byte("0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef\n"), 0o600); err != nil {
		t.Fatalf("write reg KEK: %v", err)
	}
	if err := os.WriteFile(gametesKEKPath, []byte("fedcba9876543210fedcba9876543210fedcba9876543210fedcba9876543210\n"), 0o600); err != nil {
		t.Fatalf("write gametes KEK: %v", err)
	}
	if err := os.WriteFile(pgPassPath, []byte("pg-secret-password\n"), 0o600); err != nil {
		t.Fatalf("write pg pass: %v", err)
	}

	env := map[string]string{
		"SERVICE_NAME":                "character-registry",
		"SERVICE_NAMESPACE":           "character-sheet",
		"ENVIRONMENT":                 "local",
		"DB_HOST":                     "127.0.0.1",
		"DB_NAME":                     "princesspink",
		"DB_USER":                     "character_registry_app",
		"DB_PASSWORD_FILE":            pgPassPath,
		"CHARACTER_REGISTRY_KEK_FILE": regKEKPath,
		"SQLITE_GAMETES_KEK_FILE":     gametesKEKPath,
		"REFDATA_DIR":                 "/tmp/refdata",
		"OUTBOX_STREAM_NAME":          "SIMULATION_LIFECYCLE",
		"OUTBOX_POLL_INTERVAL":        "250ms",
		"OUTBOX_PUBLISH_TIMEOUT":      "4s",
		"OUTBOX_BATCH_SIZE":           "50",
		"SERVER_GRPC_PORT":            "50051",
		"SERVER_ADMIN_PORT":           "9090",
		"NATS_URL":                    "nats://127.0.0.1:4222",
	}

	cfg, err := Load(context.Background(), sharedcfg.WithLookupEnv(func(k string) (string, bool) {
		v, ok := env[k]
		return v, ok
	}))
	if err != nil {
		t.Fatalf("Load returned unexpected error: %v", err)
	}

	if cfg.Encryption.KEKFile != regKEKPath {
		t.Fatalf("Encryption.KEKFile = %q, want %q", cfg.Encryption.KEKFile, regKEKPath)
	}
	if cfg.GametesEncryption.KEKFile != gametesKEKPath {
		t.Fatalf("GametesEncryption.KEKFile = %q, want %q", cfg.GametesEncryption.KEKFile, gametesKEKPath)
	}
	manifest, desire, mammary := cfg.RefData.ResolvedPaths()
	if !strings.HasSuffix(manifest, "manifest.json") || !strings.HasSuffix(desire, DefaultDesireReferenceCurvesFile) || !strings.HasSuffix(mammary, DefaultMammaryReferenceCurvesFile) {
		t.Fatalf("unexpected resolved refdata paths: %q, %q, %q", manifest, desire, mammary)
	}
	if !cfg.RefData.Configured() || !cfg.RefData.ShouldVerifyOnStartup() {
		t.Fatal("expected RefData.Configured() and ShouldVerifyOnStartup() to be true")
	}
	if cfg.Outbox.BatchSize != 50 || cfg.Outbox.PollInterval != 250*time.Millisecond {
		t.Fatalf("unexpected outbox config: %+v", cfg.Outbox)
	}
}

func TestLoadRejectsSharedKEKAndInvalidBounds(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	sharedKEKPath := filepath.Join(tmpDir, "shared-kek")
	pgPassPath := filepath.Join(tmpDir, "pg-pass")
	if err := os.WriteFile(sharedKEKPath, []byte("0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef\n"), 0o600); err != nil {
		t.Fatalf("write shared KEK: %v", err)
	}
	if err := os.WriteFile(pgPassPath, []byte("local-dev-pass\n"), 0o600); err != nil {
		t.Fatalf("write pg pass: %v", err)
	}

	env := map[string]string{
		"SERVICE_NAME":                 "character-registry",
		"SERVICE_NAMESPACE":            "character-sheet",
		"ENVIRONMENT":                  "local",
		"DB_HOST":                      "127.0.0.1",
		"DB_NAME":                      "princesspink",
		"DB_USER":                      "character_registry_migrator",
		"DB_PASSWORD_FILE":             pgPassPath,
		"CHARACTER_REGISTRY_KEK_FILE":  sharedKEKPath,
		"SQLITE_GAMETES_KEK_FILE":      sharedKEKPath,
		"DESIRE_REFERENCE_CURVES_PATH": "/tmp/desire.sqlite",
	}

	_, err := LoadMigrate(context.Background(), sharedcfg.WithLookupEnv(func(k string) (string, bool) {
		v, ok := env[k]
		return v, ok
	}))
	if !errors.Is(err, sharedcfg.ErrInvalidValue) || !errors.Is(err, sharedcfg.ErrMissingRequired) {
		t.Fatalf("expected ErrInvalidValue (shared KEK) and ErrMissingRequired (incomplete refdata paths), got %v", err)
	}
}

func TestValidateCloudRefDataAndOutbox(t *testing.T) {
	t.Parallel()

	refCfg := RefDataConfig{}
	if err := refCfg.ValidateForEnvironment(sharedcfg.EnvironmentLocal); err != nil {
		t.Fatalf("local environment should allow unconfigured refdata, got %v", err)
	}
	if err := refCfg.ValidateForEnvironment(sharedcfg.EnvironmentProd); !errors.Is(err, sharedcfg.ErrMissingRequired) {
		t.Fatalf("expected ErrMissingRequired in prod when refdata unconfigured, got %v", err)
	}

	disabled := false
	insecureRef := RefDataConfig{
		Dir:             "/etc/princesspink/refdata",
		VerifyOnStartup: &disabled,
	}
	if err := insecureRef.ValidateForEnvironment(sharedcfg.EnvironmentStaging); !errors.Is(err, sharedcfg.ErrInsecureCloudConfig) {
		t.Fatalf("expected ErrInsecureCloudConfig when REFDATA_VERIFY_ON_STARTUP=false in cloud, got %v", err)
	}

	nulRef := RefDataConfig{Dir: "bad\x00path"}
	if err := nulRef.Validate(); !errors.Is(err, sharedcfg.ErrInvalidValue) {
		t.Fatalf("expected ErrInvalidValue for NUL byte in refdata path, got %v", err)
	}

	badOutbox := OutboxConfig{
		StreamName:     " ",
		PollInterval:   0,
		PublishTimeout: -time.Second,
		BatchSize:      9999,
	}
	if err := badOutbox.Validate(); !errors.Is(err, sharedcfg.ErrInvalidValue) {
		t.Fatalf("expected ErrInvalidValue for invalid outbox config, got %v", err)
	}

	falseVal := false
	badUpstreams := UpstreamClientsConfig{
		UserAdminTarget:     "bad\x00target",
		ChatServiceTarget:   "bad\x00chat",
		ClientTLSCertFile:   "/tmp/cert.pem",
		ClientTLSEnabled:    &falseVal,
		ClientMTLSEnabled:   &falseVal,
		ClientTLSMinVersion: "1.2",
		CallTimeout:         -time.Second,
		ChatCallTimeout:     -time.Second,
	}
	if err := badUpstreams.Validate(); !errors.Is(err, sharedcfg.ErrInvalidValue) {
		t.Fatalf("expected ErrInvalidValue for bad UpstreamClientsConfig, got %v", err)
	}
	if err := badUpstreams.ValidateForEnvironment(sharedcfg.EnvironmentProd); !errors.Is(err, sharedcfg.ErrInsecureCloudConfig) {
		t.Fatalf("expected ErrInsecureCloudConfig for bad cloud UpstreamClientsConfig, got %v", err)
	}
	emptyCloudUpstreams := UpstreamClientsConfig{CallTimeout: 5 * time.Second}
	if err := emptyCloudUpstreams.ValidateForEnvironment(sharedcfg.EnvironmentProd); !errors.Is(err, sharedcfg.ErrMissingRequired) {
		t.Fatalf("expected ErrMissingRequired for missing upstream targets in prod, got %v", err)
	}

	badGDPR := GDPRConsumerConfig{
		StreamName:   "",
		ConsumerName: "",
		PollTimeout:  0,
		BatchSize:    9999,
	}
	if err := badGDPR.Validate(); !errors.Is(err, sharedcfg.ErrInvalidValue) {
		t.Fatalf("expected ErrInvalidValue for invalid GDPRConsumerConfig, got %v", err)
	}

	badGov := GovernanceConsumerConfig{
		StreamName:   "",
		ConsumerName: "",
		PollTimeout:  0,
		BatchSize:    9999,
	}
	if err := badGov.Validate(); !errors.Is(err, sharedcfg.ErrInvalidValue) {
		t.Fatalf("expected ErrInvalidValue for invalid GovernanceConsumerConfig, got %v", err)
	}

	badXfer := TransferPolicyConfig{
		MaxPendingRequestsPerUser: 0,
		PostDeclineCooldown:       -time.Second,
		SweepInterval:             0,
		SweepBatchSize:            99999,
	}
	if err := badXfer.Validate(); !errors.Is(err, sharedcfg.ErrInvalidValue) {
		t.Fatalf("expected ErrInvalidValue for invalid TransferPolicyConfig, got %v", err)
	}
}
