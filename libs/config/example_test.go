// SPDX-License-Identifier: BSD-3-Clause

package config_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"

	"github.com/ladrost/princesspink/libs/config"
)

func ExampleLoad() {
	type AppConfig struct {
		Service    config.ServiceInfo
		Log        config.LogConfig
		EcoMode    config.EcoModeConfig
		DBPassword config.Secret `env:"DB_PASSWORD" required:"true"`
	}

	dir, err := os.MkdirTemp("", "princesspink-config-example-*")
	if err != nil {
		panic(err)
	}
	defer func() {
		if rmErr := os.RemoveAll(dir); rmErr != nil {
			panic(rmErr)
		}
	}()

	secretPath := filepath.Join(dir, "db-password")
	if err = os.WriteFile(secretPath, []byte("s3cr3t-from-csi-volume\n"), 0o600); err != nil {
		panic(err)
	}

	env := map[string]string{
		"SERVICE_NAME":     "user-admin",
		"ENVIRONMENT":      "local",
		"DB_PASSWORD_FILE": secretPath,
		"LOG_LEVEL":        "DEBUG",
	}

	cfg, err := config.LoadWithOptions[AppConfig](
		context.Background(),
		config.WithLookupEnv(func(key string) (string, bool) {
			v, ok := env[key]
			return v, ok
		}),
	)
	if err != nil {
		panic(err)
	}

	fmt.Println(cfg.Service.Name, cfg.Service.Environment, cfg.Log.Level)
	fmt.Println(cfg.DBPassword.String())
	fmt.Println(cfg.DBPassword.Expose() == "s3cr3t-from-csi-volume")
	// Output:
	// user-admin local DEBUG
	// [REDACTED]
	// true
}

func ExampleSecret() {
	secret := config.NewSecret("jwt-ed25519-private-key")

	encoded, err := json.Marshal(struct {
		Key config.Secret `json:"key"`
	}{Key: secret})
	if err != nil {
		panic(err)
	}

	var buf bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{
		ReplaceAttr: func(_ []string, a slog.Attr) slog.Attr {
			if a.Key == slog.TimeKey {
				return slog.Attr{}
			}
			return a
		},
	}))
	logger.InfoContext(context.Background(), "loaded", slog.Any("key", secret))

	fmt.Println(secret.String())
	fmt.Println(string(encoded))
	fmt.Print(buf.String())
	// Output:
	// [REDACTED]
	// {"key":"[REDACTED]"}
	// level=INFO msg=loaded key=[REDACTED]
}

func ExampleBuildInfo() {
	info := config.NewBuildInfo("0.1.0", "a1b2c3d", "2026-12-02T18:00:00Z")
	fmt.Println(info.String())
	// Output:
	// 0.1.0 (commit=a1b2c3d, built=2026-12-02T18:00:00Z)
}

func ExampleValidateCloudTLS() {
	insecurePG := config.PostgresConfig{
		Host:          "pg.snet-postgresql.internal",
		Port:          5432,
		Database:      "princesspink",
		SSLMode:       "require",
		TLSMinVersion: "1.3",
		IOMethod:      "worker",
	}

	err := config.ValidateCloudTLS(insecurePG, config.EnvironmentProd)
	fmt.Println(errors.Is(err, config.ErrInsecureCloudConfig))

	insecureWS := config.WebSocketConfig{
		Class:          config.WebSocketClassUserFacing,
		Endpoint:       "ws://app.princesspink.example/chat/ws",
		AllowedOrigins: []string{"*"},
		TLSEnabled:     true,
		TLSMinVersion:  "1.3",
	}

	wsErr := config.ValidateCloudTLS(insecureWS, config.EnvironmentProd)
	fmt.Println(errors.Is(wsErr, config.ErrInsecureCloudConfig))

	removedIOWorkers := config.PostgresConfig{
		Host:                "pg.snet-postgresql.internal",
		Port:                5432,
		Database:            "princesspink",
		SSLMode:             "verify-full",
		TLSMinVersion:       "1.3",
		IOMethod:            "worker",
		DeprecatedIOWorkers: "4",
	}
	pgParamErr := config.ValidateCloudTLS(removedIOWorkers, config.EnvironmentProd)
	fmt.Println(errors.Is(pgParamErr, config.ErrUnsupportedPostgresParameter))
	// Output:
	// true
	// true
	// true
}

func ExamplePostQuantumCurvePreferences() {
	hybrid := config.PostQuantumHybridCurvePreferences()
	withPure := config.PostQuantumCurvePreferences(true)
	fmt.Println(len(hybrid), config.IsPostQuantumCurve(hybrid[0]), len(withPure))
	// Output:
	// 3 true 4
}

func ExampleEncryptionConfig() {
	dir, err := os.MkdirTemp("", "princesspink-enc-example-*")
	if err != nil {
		panic(err)
	}
	defer func() {
		if rmErr := os.RemoveAll(dir); rmErr != nil {
			panic(rmErr)
		}
	}()

	kekPath := filepath.Join(dir, "kek-user-admin")
	hexKEK := "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef" +
		"fedcba9876543210fedcba9876543210fedcba9876543210fedcba9876543210"
	if err = os.WriteFile(kekPath, []byte(hexKEK+"\n"), 0o600); err != nil {
		panic(err)
	}

	env := map[string]string{
		"ENVIRONMENT":         "prod",
		"KEK_FILE":            kekPath,
		"ENCRYPTION_AEAD_ALG": "AES_256_GCM",
		"TLS_PQ_REQUIRED":     "true",
	}
	cfg, err := config.LoadWithOptions[config.EncryptionConfig](
		context.Background(),
		config.WithLookupEnv(func(key string) (string, bool) {
			v, ok := env[key]
			return v, ok
		}),
	)
	if err != nil {
		panic(err)
	}

	downgraded := cfg
	downgraded.TLSRequirePQ = false
	pqErr := config.ValidateCloudTLS(downgraded, config.EnvironmentProd)

	fmt.Println(cfg.AEADAlgorithm, cfg.KEK.String(), cfg.TLSRequirePQ)
	fmt.Println(errors.Is(pqErr, config.ErrInsecureCloudConfig))
	// Output:
	// AES_256_GCM [REDACTED] true
	// true
}

func ExampleSysAdminAzureConfig() {
	mockCfg := config.SysAdminAzureConfig{
		Provider:        config.SysAdminProviderLocalMock,
		AuthMode:        config.SysAdminAuthModeWorkloadIdentity,
		RequireAdminMFA: true,
	}

	localErr := config.ValidateCloudTLS(mockCfg, config.EnvironmentLocal)
	prodErr := config.ValidateCloudTLS(mockCfg, config.EnvironmentProd)

	fmt.Println(localErr == nil)
	fmt.Println(errors.Is(prodErr, config.ErrInsecureCloudConfig))
	// Output:
	// true
	// true
}

func ExampleGRPCClientTLSConfig() {
	server := config.ServerConfig{
		TLSEnabled:    true,
		MTLSEnabled:   true,
		TLSMinVersion: "1.3",
		TLSCertFile:   "/mnt/certs/tls.crt",
		TLSKeyFile:    "/mnt/certs/tls.key",
		TLSCAFile:     "/mnt/certs/ca.crt",
	}
	enc := config.EncryptionConfig{TLSRequirePQ: true}

	clientTLS := config.GRPCClientTLSConfig{
		TLSServerName: "user-admin.user-admin.svc",
	}
	enabled, opts := clientTLS.ResolveWithEncryption(server, enc)

	disableMTLS := false
	downgraded := config.GRPCClientTLSConfig{MTLSEnabled: &disableMTLS}
	cloudErr := config.ValidateCloudTLS(downgraded, config.EnvironmentProd)

	fmt.Println(enabled, opts.MTLSEnabled, opts.ServerName, errors.Is(cloudErr, config.ErrInsecureCloudConfig))
	// Output:
	// true true user-admin.user-admin.svc true
}
