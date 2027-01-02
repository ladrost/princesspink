// SPDX-License-Identifier: BSD-3-Clause

package config_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	sharedcfg "github.com/ladrost/princesspink/libs/config"
	svccfg "github.com/ladrost/princesspink/services/attr-waking-heart-rate/internal/config"
)

func mapLookup(env map[string]string) sharedcfg.Option {
	return sharedcfg.WithLookupEnv(func(key string) (string, bool) {
		v, ok := env[key]
		return v, ok
	})
}

func TestLoadLocalDefaults(t *testing.T) {
	t.Parallel()

	cfg, err := svccfg.Load(t.Context(), mapLookup(map[string]string{
		"SERVICE_NAME":      "attr-waking-heart-rate",
		"SERVICE_NAMESPACE": "character-sheet",
		"ENVIRONMENT":       "local",
	}))
	if err != nil {
		t.Fatalf("Load(local) error: %v", err)
	}
	if cfg.Service.Name != "attr-waking-heart-rate" {
		t.Errorf("Service.Name = %q, want attr-waking-heart-rate", cfg.Service.Name)
	}
	if cfg.Service.Namespace != "character-sheet" {
		t.Errorf("Service.Namespace = %q, want character-sheet", cfg.Service.Namespace)
	}
	if cfg.Server.GRPCPort != 50051 {
		t.Errorf("Server.GRPCPort = %d, want 50051", cfg.Server.GRPCPort)
	}
	if cfg.Server.AdminPort != 9090 {
		t.Errorf("Server.AdminPort = %d, want 9090", cfg.Server.AdminPort)
	}
}

func TestLoadRejectsMissingServiceName(t *testing.T) {
	t.Parallel()

	_, err := svccfg.Load(t.Context(), mapLookup(map[string]string{
		"ENVIRONMENT": "local",
	}))
	if !errors.Is(err, sharedcfg.ErrMissingRequired) {
		t.Fatalf("Load(missing SERVICE_NAME) err = %v, want wrapping ErrMissingRequired", err)
	}
}

func TestLoadCloudGuardrails(t *testing.T) {
	t.Parallel()

	t.Run("rejects insecure cloud defaults", func(t *testing.T) {
		t.Parallel()

		_, err := svccfg.Load(t.Context(), mapLookup(map[string]string{
			"SERVICE_NAME":      "attr-waking-heart-rate",
			"SERVICE_NAMESPACE": "character-sheet",
			"ENVIRONMENT":       "prod",
		}))
		if !errors.Is(err, sharedcfg.ErrInsecureCloudConfig) {
			t.Fatalf("Load(prod without TLS) err = %v, want wrapping ErrInsecureCloudConfig", err)
		}
	})

	t.Run("rejects disabled PQ TLS in cloud", func(t *testing.T) {
		t.Parallel()

		dir := t.TempDir()
		certPath := filepath.Join(dir, "server.crt")
		keyPath := filepath.Join(dir, "server.key")
		caPath := filepath.Join(dir, "ca.crt")
		for _, p := range []string{certPath, keyPath, caPath} {
			if err := os.WriteFile(p, []byte("placeholder"), 0o600); err != nil {
				t.Fatalf("write %s: %v", p, err)
			}
		}

		_, err := svccfg.Load(t.Context(), mapLookup(map[string]string{
			"SERVICE_NAME":                "attr-waking-heart-rate",
			"SERVICE_NAMESPACE":           "character-sheet",
			"ENVIRONMENT":                 "staging",
			"SERVER_TLS_ENABLED":          "true",
			"SERVER_MTLS_ENABLED":         "true",
			"SERVER_TLS_MIN_VERSION":      "1.3",
			"SERVER_TLS_CERT_FILE":        certPath,
			"SERVER_TLS_KEY_FILE":         keyPath,
			"SERVER_TLS_CA_FILE":          caPath,
			"TLS_PQ_REQUIRED":             "false",
			"OTEL_EXPORTER_OTLP_INSECURE": "false",
		}))
		if !errors.Is(err, sharedcfg.ErrInsecureCloudConfig) {
			t.Fatalf("Load(staging TLS_PQ_REQUIRED=false) err = %v, want wrapping ErrInsecureCloudConfig", err)
		}
	})
}
