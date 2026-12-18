// SPDX-License-Identifier: BSD-3-Clause

package config_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	sharedcfg "github.com/ladrost/princesspink/libs/config"
	svccfg "github.com/ladrost/princesspink/services/chat-service/internal/config"
)

func TestLoadLocalDefaultsAndValidation(t *testing.T) {
	t.Parallel()

	kekPath := filepath.Join(t.TempDir(), "kek-chat")
	if err := os.WriteFile(kekPath, []byte("0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"), 0o600); err != nil {
		t.Fatalf("write kek file: %v", err)
	}

	env := map[string]string{
		"SERVICE_NAME":            "chat-service",
		"SERVICE_NAMESPACE":       "chat",
		"ENVIRONMENT":             "local",
		"DB_HOST":                 "127.0.0.1",
		"DB_PORT":                 "5432",
		"DB_NAME":                 "princesspink",
		"DB_USER":                 "chat_service_app",
		"DB_SSLMODE":              "disable",
		"NATS_URL":                "nats://127.0.0.1:4222",
		"CHAT_KEK_FILE":           kekPath,
		"OUTBOX_BATCH_SIZE":       "50",
		"CHAT_MESSAGE_RATE_LIMIT": "15",
	}

	cfg, err := svccfg.Load(t.Context(), sharedcfg.WithLookupEnv(mapLookup(env)))
	if err != nil {
		t.Fatalf("Load(local) unexpected error: %v", err)
	}
	if cfg.Outbox.WorldStreamName != svccfg.DefaultWorldOutboxStreamName ||
		cfg.Outbox.GroupStreamName != svccfg.DefaultGroupOutboxStreamName ||
		cfg.Outbox.DMStreamName != svccfg.DefaultDMOutboxStreamName {
		t.Fatalf("unexpected outbox stream defaults: %+v", cfg.Outbox)
	}
	if cfg.ChatPolicy.WorldSwitchCooldown != 30*time.Second || cfg.ChatPolicy.MessageRateLimit != 15 {
		t.Fatalf("unexpected chat policy: %+v", cfg.ChatPolicy)
	}
	if !cfg.GDPRConsumer.IsEnabled() || cfg.GDPRConsumer.ConsumerName != svccfg.DefaultGDPRConsumerName {
		t.Fatalf("unexpected gdpr consumer config: %+v", cfg.GDPRConsumer)
	}
	if cfg.Upstreams.GMMFARequired() {
		t.Fatal("expected GMMFARequired=false by default")
	}
}

func TestLoadMigrateAndValidationErrors(t *testing.T) {
	t.Parallel()

	kekPath := filepath.Join(t.TempDir(), "kek-chat")
	if err := os.WriteFile(kekPath, []byte("0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"), 0o600); err != nil {
		t.Fatalf("write kek file: %v", err)
	}

	migCfg, err := svccfg.LoadMigrate(t.Context(), sharedcfg.WithLookupEnv(mapLookup(map[string]string{
		"SERVICE_NAME":      "chat-service",
		"SERVICE_NAMESPACE": "chat",
		"ENVIRONMENT":       "local",
		"DB_HOST":           "127.0.0.1",
		"DB_NAME":           "princesspink",
		"DB_USER":           "chat_service_app",
		"DB_SSLMODE":        "disable",
		"CHAT_KEK_FILE":     kekPath,
	})))
	if err != nil {
		t.Fatalf("LoadMigrate(local) error: %v", err)
	}
	if migCfg.Encryption.KEK.IsEmpty() {
		t.Fatal("expected CHAT_KEK_FILE to load Encryption.KEK")
	}

	if err := (svccfg.OutboxConfig{
		PollInterval:    0,
		BatchSize:       0,
		PublishTimeout:  0,
		WorldStreamName: "",
	}).Validate(); err == nil {
		t.Fatal("expected OutboxConfig.Validate failure")
	}

	if err := (svccfg.ChatPolicyConfig{
		WorldSwitchCooldown: -time.Second,
		MessageRateLimit:    0,
		MessageRateWindow:   100 * time.Millisecond,
	}).Validate(); err == nil {
		t.Fatal("expected ChatPolicyConfig.Validate failure")
	}

	if err := (svccfg.GDPRConsumerConfig{
		StreamName:   "",
		ConsumerName: "",
		BatchSize:    0,
		PollTimeout:  0,
	}).Validate(); err == nil {
		t.Fatal("expected GDPRConsumerConfig.Validate failure")
	}

	if err := (svccfg.UpstreamClientsConfig{
		UserAdminTarget: "bad\x00host",
		CallTimeout:     0,
	}).Validate(); err == nil {
		t.Fatal("expected UpstreamClientsConfig.Validate failure")
	}

	if err := (svccfg.UpstreamClientsConfig{}).ValidateForEnvironment(sharedcfg.EnvironmentProd); err == nil {
		t.Fatal("expected UpstreamClientsConfig.ValidateForEnvironment(prod) failure when upstream targets unset")
	}
	if err := (svccfg.UpstreamClientsConfig{}).ValidateForEnvironment(sharedcfg.EnvironmentLocal); err != nil {
		t.Fatalf("expected nil for local ValidateForEnvironment, got %v", err)
	}
}

func mapLookup(m map[string]string) func(string) (string, bool) {
	return func(k string) (string, bool) {
		v, ok := m[k]
		return v, ok
	}
}
