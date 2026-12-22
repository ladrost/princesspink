// SPDX-License-Identifier: BSD-3-Clause

package config_test

import (
	"context"
	"errors"
	"testing"

	"github.com/ladrost/princesspink/libs/config"
)

func TestGRPCClientTLSConfigValidationAndResolution(t *testing.T) {
	t.Run("defaults inherit server and encryption settings", func(t *testing.T) {
		server := config.ServerConfig{
			TLSEnabled:            true,
			MTLSEnabled:           true,
			TLSMinVersion:         "1.3",
			TLSCertFile:           "/mnt/certs/srv.crt",
			TLSKeyFile:            "/mnt/certs/srv.key",
			TLSCAFile:             "/mnt/certs/ca.crt",
			TLSAllowPureMLKEM1024: true,
		}
		enc := config.EncryptionConfig{
			TLSRequirePQ:          true,
			TLSAllowPureMLKEM1024: true,
		}
		var clientCfg config.GRPCClientTLSConfig

		if err := clientCfg.Validate(); err != nil {
			t.Fatalf("Validate() unexpected error: %v", err)
		}
		if err := clientCfg.ValidateForEnvironment(config.EnvironmentProd); err != nil {
			t.Fatalf("ValidateForEnvironment(prod) unexpected error: %v", err)
		}

		enabled, opts := clientCfg.ResolveWithEncryption(server, enc)
		if !enabled || !opts.MTLSEnabled || opts.MinVersion != "1.3" {
			t.Fatalf("unexpected resolved flags: enabled=%v mtls=%v min=%q", enabled, opts.MTLSEnabled, opts.MinVersion)
		}
		if opts.CertFile != server.TLSCertFile || opts.KeyFile != server.TLSKeyFile || opts.CAFile != server.TLSCAFile {
			t.Fatalf("unexpected resolved cert paths: %+v", opts)
		}
		if opts.RequirePQ == nil || !*opts.RequirePQ || !opts.AllowPureMLKEM1024 {
			t.Fatalf("expected PQ policy preserved: %+v", opts)
		}

		statelessEnabled, statelessOpts := clientCfg.ResolveForServer(server)
		if !statelessEnabled || !statelessOpts.AllowPureMLKEM1024 || statelessOpts.CertFile != server.TLSCertFile {
			t.Fatalf("unexpected ResolveForServer result: enabled=%v opts=%+v", statelessEnabled, statelessOpts)
		}
	})

	t.Run("explicit overrides trim and replace inherited paths and flags", func(t *testing.T) {
		disable := false
		enable := true
		server := config.ServerConfig{
			TLSEnabled:            true,
			MTLSEnabled:           true,
			TLSMinVersion:         "1.3",
			TLSCertFile:           "/mnt/certs/srv.crt",
			TLSKeyFile:            "/mnt/certs/srv.key",
			TLSCAFile:             "/mnt/certs/ca.crt",
			TLSAllowPureMLKEM1024: false,
		}
		clientCfg := config.GRPCClientTLSConfig{
			TLSEnabled:    &disable,
			MTLSEnabled:   &disable,
			TLSMinVersion: " 1.2 ",
			TLSCertFile:   " /mnt/client/tls.crt ",
			TLSKeyFile:    " /mnt/client/tls.key ",
			TLSCAFile:     " /mnt/client/ca.crt ",
			TLSServerName: " user-admin.user-admin.svc ",
		}
		if err := clientCfg.Validate(); err != nil {
			t.Fatalf("Validate() unexpected error: %v", err)
		}

		enc := config.EncryptionConfig{TLSRequirePQ: true}
		enabled, opts := clientCfg.ResolveWithEncryption(server, enc)
		if enabled || opts.MTLSEnabled {
			t.Fatalf("unexpected enabled=%v mtls=%v", enabled, opts.MTLSEnabled)
		}
		// Ensure enable override also works cleanly when server defaults to plaintext.
		plainServer := config.ServerConfig{TLSEnabled: false, MTLSEnabled: false}
		enableClient := config.GRPCClientTLSConfig{TLSEnabled: &enable, MTLSEnabled: &enable}
		enabled2, opts2 := enableClient.ResolveForServer(plainServer)
		if !enabled2 || !opts2.MTLSEnabled {
			t.Fatalf("expected enabled=true mtls=true, got enabled=%v mtls=%v", enabled2, opts2.MTLSEnabled)
		}
		if opts.MinVersion != "1.2" || opts.CertFile != "/mnt/client/tls.crt" || opts.KeyFile != "/mnt/client/tls.key" ||
			opts.CAFile != "/mnt/client/ca.crt" || opts.ServerName != "user-admin.user-admin.svc" {
			t.Fatalf("unexpected overridden opts: %+v", opts)
		}
		// Ensure returned RequirePQ does not share a mutable pointer across calls.
		*opts.RequirePQ = false
		_, second := clientCfg.ResolveWithEncryption(server, enc)
		if second.RequirePQ == nil || !*second.RequirePQ {
			t.Fatalf("expected cloned RequirePQ pointer")
		}
	})

	t.Run("validation rejects NUL bytes, unpaired certs, invalid TLS min version, and mTLS without TLS", func(t *testing.T) {
		disable := false
		enable := true
		badCases := []struct {
			name string
			cfg  config.GRPCClientTLSConfig
		}{
			{name: "nul min version", cfg: config.GRPCClientTLSConfig{TLSMinVersion: "1.3\x00"}},
			{name: "nul cert", cfg: config.GRPCClientTLSConfig{TLSCertFile: "/tmp/a\x00.crt", TLSKeyFile: "/tmp/a.key"}},
			{name: "nul key", cfg: config.GRPCClientTLSConfig{TLSCertFile: "/tmp/a.crt", TLSKeyFile: "/tmp/a\x00.key"}},
			{name: "nul ca", cfg: config.GRPCClientTLSConfig{TLSCAFile: "/tmp/ca\x00.crt"}},
			{name: "nul server name", cfg: config.GRPCClientTLSConfig{TLSServerName: "svc\x00.internal"}},
			{name: "invalid min version", cfg: config.GRPCClientTLSConfig{TLSMinVersion: "1.1"}},
			{name: "cert without key", cfg: config.GRPCClientTLSConfig{TLSCertFile: "/tmp/a.crt"}},
			{name: "key without cert", cfg: config.GRPCClientTLSConfig{TLSKeyFile: "/tmp/a.key"}},
			{name: "mtls enabled with tls disabled", cfg: config.GRPCClientTLSConfig{TLSEnabled: &disable, MTLSEnabled: &enable}},
		}
		for _, tc := range badCases {
			t.Run(tc.name, func(t *testing.T) {
				err := tc.cfg.Validate()
				if !errors.Is(err, config.ErrInvalidValue) {
					t.Fatalf("Validate() = %v, want ErrInvalidValue", err)
				}
			})
		}
	})

	t.Run("Load binds nested GRPCClientTLSConfig and envPrefix cleanly", func(t *testing.T) {
		type upstreamCfg struct {
			ClientTLS config.GRPCClientTLSConfig
			AuthTLS   config.GRPCClientTLSConfig `envPrefix:"AUTH_"`
		}
		type appCfg struct {
			Service  config.ServiceInfo
			Upstream upstreamCfg
		}

		env := map[string]string{
			"SERVICE_NAME":                     "character-registry",
			"ENVIRONMENT":                      "local",
			"GRPC_CLIENT_TLS_ENABLED":          "true",
			"GRPC_CLIENT_MTLS_ENABLED":         "true",
			"GRPC_CLIENT_TLS_MIN_VERSION":      "1.3",
			"GRPC_CLIENT_TLS_CERT_FILE":        "/tmp/client.crt",
			"GRPC_CLIENT_TLS_KEY_FILE":         "/tmp/client.key",
			"GRPC_CLIENT_TLS_CA_FILE":          "/tmp/ca.crt",
			"GRPC_CLIENT_TLS_SERVER_NAME":      "user-admin.user-admin.svc",
			"AUTH_GRPC_CLIENT_TLS_SERVER_NAME": "auth.user-admin.svc",
		}
		loaded, err := config.LoadWithOptions[appCfg](context.Background(), config.WithLookupEnv(func(k string) (string, bool) {
			v, ok := env[k]
			return v, ok
		}))
		if err != nil {
			t.Fatalf("LoadWithOptions() unexpected error: %v", err)
		}
		if loaded.Upstream.ClientTLS.TLSEnabled == nil || !*loaded.Upstream.ClientTLS.TLSEnabled ||
			loaded.Upstream.ClientTLS.MTLSEnabled == nil || !*loaded.Upstream.ClientTLS.MTLSEnabled ||
			loaded.Upstream.ClientTLS.TLSServerName != "user-admin.user-admin.svc" ||
			loaded.Upstream.AuthTLS.TLSServerName != "auth.user-admin.svc" {
			t.Fatalf("unexpected loaded upstream TLS config: %+v", loaded.Upstream)
		}
	})
}
