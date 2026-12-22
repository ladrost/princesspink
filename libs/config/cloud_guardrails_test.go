// SPDX-License-Identifier: BSD-3-Clause

package config_test

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"testing"

	"github.com/ladrost/princesspink/libs/config"
)

func buildTestPostgresURI(rawPassword, rawQuery string) string {
	u := url.URL{
		Scheme:   "postgres",
		User:     url.UserPassword("app", rawPassword),
		Host:     "pg.internal:5432",
		Path:     "/pp",
		RawQuery: rawQuery,
	}
	return u.String()
}

var cloudEnvs = []config.Environment{
	config.EnvironmentDev,
	config.EnvironmentStaging,
	config.EnvironmentProd,
}

func setValidCloudEnv(t *testing.T, env config.Environment, certFile string) {
	t.Helper()

	t.Setenv("SERVICE_NAME", "sysadmin-service")
	t.Setenv("SERVICE_NAMESPACE", "sysadmin")
	t.Setenv("ENVIRONMENT", env.String())

	// ServerConfig
	t.Setenv("SERVER_TLS_ENABLED", "true")
	t.Setenv("SERVER_MTLS_ENABLED", "true")
	t.Setenv("SERVER_TLS_MIN_VERSION", "1.3")
	t.Setenv("SERVER_TLS_CERT_FILE", "/mnt/certs/tls.crt")
	t.Setenv("SERVER_TLS_KEY_FILE", "/mnt/certs/tls.key")
	t.Setenv("SERVER_TLS_CA_FILE", "/mnt/certs/ca.crt")
	t.Setenv("SERVER_TLS_INSECURE_SKIP_VERIFY", "false")

	// WebSocketConfig (USER_FACING)
	t.Setenv("WS_CLASS", "user_facing")
	t.Setenv("WS_ENDPOINT", "wss://app.princesspink.example/chat/ws")
	t.Setenv("WS_ALLOWED_ORIGINS", "https://app.princesspink.example")
	t.Setenv("WS_TLS_ENABLED", "true")
	t.Setenv("WS_TLS_MIN_VERSION", "1.3")
	t.Setenv("WS_TLS_INSECURE_SKIP_VERIFY", "false")

	// PostgresConfig
	t.Setenv("DB_HOST", "pg.snet-postgresql.internal")
	t.Setenv("DB_PORT", "5432")
	t.Setenv("DB_NAME", "princesspink")
	t.Setenv("DB_USER", "sysadmin_app")
	t.Setenv("DB_SSLMODE", "verify-full")
	t.Setenv("DB_TLS_MIN_VERSION", "1.3")
	t.Setenv("DB_IO_METHOD", "worker")
	t.Setenv("DB_IO_MIN_WORKERS", "2")
	t.Setenv("DB_IO_MAX_WORKERS", "8")

	// EncryptionConfig
	kekFile := writeTempSecretFile(t, t.TempDir(), "kek-sysadmin", testValidHexKEK+"\n")
	t.Setenv("KEK_FILE", kekFile)
	t.Setenv("ENCRYPTION_AEAD_ALG", "AES_256_GCM")
	t.Setenv("TLS_PQ_REQUIRED", "true")

	// NATSConfig
	t.Setenv("NATS_URL", "tls://nats-0.messaging.svc:4222,tls://nats-1.messaging.svc:4222")
	t.Setenv("NATS_TLS_ENABLED", "true")
	t.Setenv("NATS_MTLS_ENABLED", "true")
	t.Setenv("NATS_TLS_MIN_VERSION", "1.3")
	t.Setenv("NATS_TLS_CERT_FILE", "/mnt/certs/nats.crt")
	t.Setenv("NATS_TLS_KEY_FILE", "/mnt/certs/nats.key")
	t.Setenv("NATS_TLS_CA_FILE", "/mnt/certs/nats-ca.crt")
	t.Setenv("NATS_TLS_INSECURE_SKIP_VERIFY", "false")

	// TelemetryConfig
	t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", "https://otel-collector.observability.svc:4317")
	t.Setenv("OTEL_EXPORTER_OTLP_INSECURE", "false")
	t.Setenv("OTEL_EXPORTER_OTLP_TLS_ENABLED", "true")
	t.Setenv("OTEL_EXPORTER_OTLP_MTLS_ENABLED", "true")
	t.Setenv("OTEL_EXPORTER_OTLP_TLS_MIN_VERSION", "1.3")
	t.Setenv("OTEL_EXPORTER_OTLP_TLS_CERT_FILE", "/mnt/certs/otel.crt")
	t.Setenv("OTEL_EXPORTER_OTLP_TLS_KEY_FILE", "/mnt/certs/otel.key")
	t.Setenv("OTEL_EXPORTER_OTLP_TLS_CA_FILE", "/mnt/certs/otel-ca.crt")
	t.Setenv("OTEL_EXPORTER_OTLP_TLS_INSECURE_SKIP_VERIFY", "false")
	t.Setenv("TELEMETRY_METRICS_ENABLED", "true")
	t.Setenv("TELEMETRY_METRICS_TLS_ENABLED", "true")

	// LogConfig
	t.Setenv("LOG_LEVEL", "INFO")
	t.Setenv("LOG_FORMAT", "json")

	// SQLiteConfig
	t.Setenv("SQLITE_BLOB_ENDPOINT", "https://stprincesspink.blob.core.windows.net")

	// EcoModeConfig
	t.Setenv("ECO_MODE_ENABLED", "true")
	t.Setenv("ECO_MODE_PROFILE", "BALANCED")

	// SysAdminAzureConfig
	t.Setenv("SYSADMIN_AZURE_PROVIDER", "azure")
	t.Setenv("SYSADMIN_AZURE_AUTH_MODE", "workload_identity")
	t.Setenv("SYSADMIN_AZURE_TENANT_ID", "00000000-0000-0000-0000-000000000001")
	t.Setenv("SYSADMIN_AZURE_CLIENT_ID", "00000000-0000-0000-0000-000000000002")
	t.Setenv("SYSADMIN_AZURE_SUBSCRIPTION_ID", "00000000-0000-0000-0000-000000000003")
	t.Setenv("SYSADMIN_AZURE_RESOURCE_GROUP", "rg-princesspink-"+env.String())
	t.Setenv("REQUIRE_ADMIN_MFA", "true")
	if certFile != "" {
		t.Setenv("SYSADMIN_AZURE_AUTH_MODE", "service_principal_cert")
		t.Setenv("SYSADMIN_AZURE_CLIENT_CERT_FILE", certFile)
	}
}

type fullPlatformConfig struct {
	Service    config.ServiceInfo
	Server     config.ServerConfig
	GRPCClient config.GRPCClientTLSConfig
	WebSocket  config.WebSocketConfig
	Postgres   config.PostgresConfig
	Encryption config.EncryptionConfig
	NATS       config.NATSConfig
	Telemetry  config.TelemetryConfig
	Log        config.LogConfig
	SQLite     config.SQLiteConfig
	EcoMode    config.EcoModeConfig
	SysAdmin   config.SysAdminAzureConfig
}

func TestFullPlatformConfigValidInLocalAndAllCloudEnvs(t *testing.T) {
	t.Run("local defaults allow developer shortcuts", func(t *testing.T) {
		kekFile := writeTempSecretFile(t, t.TempDir(), "kek-local", testValidHexKEK+"\n")
		t.Setenv("SERVICE_NAME", "user-admin")
		t.Setenv("ENVIRONMENT", "local")
		t.Setenv("DB_SSLMODE", "disable")
		t.Setenv("KEK_FILE", kekFile)
		t.Setenv("WS_ENDPOINT", "ws://127.0.0.1:8080/chat/ws")
		t.Setenv("WS_ALLOWED_ORIGINS", "http://localhost:8080")
		t.Setenv("OTEL_EXPORTER_OTLP_INSECURE", "true")
		t.Setenv("LOG_FORMAT", "text")

		cfg, err := config.Load[fullPlatformConfig](context.Background())
		if err != nil {
			t.Fatalf("local Load() unexpected error: %v", err)
		}
		if cfg.Server.HTTPAddr() != "0.0.0.0:8080" || cfg.Server.GRPCAddr() != "0.0.0.0:50051" || cfg.Server.AdminAddr() != "0.0.0.0:9090" {
			t.Fatalf("unexpected server addresses: %s %s %s", cfg.Server.HTTPAddr(), cfg.Server.GRPCAddr(), cfg.Server.AdminAddr())
		}
		if err := config.ValidateCloudTLS(cfg, config.EnvironmentLocal); err != nil {
			t.Fatalf("ValidateCloudTLS(local) unexpected error: %v", err)
		}
	})

	for _, env := range cloudEnvs {
		t.Run("cloud valid workload_identity "+env.String(), func(t *testing.T) {
			setValidCloudEnv(t, env, "")

			cfg, err := config.Load[fullPlatformConfig](context.Background())
			if err != nil {
				t.Fatalf("cloud Load(%s) unexpected error: %v", env, err)
			}
			if err := config.ValidateCloudTLS(&cfg, env); err != nil {
				t.Fatalf("ValidateCloudTLS(%s) unexpected error: %v", env, err)
			}
		})

		t.Run("cloud valid service_principal_cert "+env.String(), func(t *testing.T) {
			dir := t.TempDir()
			certFile := writeTempSecretFile(t, dir, "sysadmin.pem", "-----BEGIN CERTIFICATE-----\nMIIB\n-----END CERTIFICATE-----\n")
			setValidCloudEnv(t, env, certFile)

			cfg, err := config.Load[fullPlatformConfig](context.Background())
			if err != nil {
				t.Fatalf("cloud Load(%s, cert) unexpected error: %v", env, err)
			}
			if cfg.SysAdmin.ClientCertFile != certFile {
				t.Fatalf("ClientCertFile = %q, want %q", cfg.SysAdmin.ClientCertFile, certFile)
			}
			if !strings.Contains(cfg.SysAdmin.ClientCert.Expose(), "BEGIN CERTIFICATE") {
				t.Fatalf("ClientCert did not load file content")
			}
			if cfg.SysAdmin.ClientCert.String() != config.RedactedValue {
				t.Fatalf("ClientCert must be redacted")
			}
		})
	}
}

func TestCloudFailFastPermutations(t *testing.T) {
	type permutation struct {
		name      string
		overrides map[string]string
		wantErr   error
	}

	permutations := []permutation{
		// --- ServerConfig ---
		{
			name:      "server TLS disabled",
			overrides: map[string]string{"SERVER_TLS_ENABLED": "false", "SERVER_MTLS_ENABLED": "false"},
			wantErr:   config.ErrInsecureCloudConfig,
		},
		{
			name:      "server mTLS disabled",
			overrides: map[string]string{"SERVER_MTLS_ENABLED": "false"},
			wantErr:   config.ErrInsecureCloudConfig,
		},
		{
			name:      "server TLS 1.2 downgraded",
			overrides: map[string]string{"SERVER_TLS_MIN_VERSION": "1.2"},
			wantErr:   config.ErrInsecureCloudConfig,
		},
		{
			name:      "server TLSInsecureSkipVerify enabled",
			overrides: map[string]string{"SERVER_TLS_INSECURE_SKIP_VERIFY": "true"},
			wantErr:   config.ErrInsecureCloudConfig,
		},

		// --- GRPCClientTLSConfig ---
		{
			name:      "grpc client TLS disabled",
			overrides: map[string]string{"GRPC_CLIENT_TLS_ENABLED": "false"},
			wantErr:   config.ErrInsecureCloudConfig,
		},
		{
			name:      "grpc client mTLS disabled",
			overrides: map[string]string{"GRPC_CLIENT_MTLS_ENABLED": "false"},
			wantErr:   config.ErrInsecureCloudConfig,
		},
		{
			name:      "grpc client TLS 1.2 downgraded",
			overrides: map[string]string{"GRPC_CLIENT_TLS_MIN_VERSION": "1.2"},
			wantErr:   config.ErrInsecureCloudConfig,
		},
		{
			name:      "TLS_PQ_REQUIRED disabled in cloud",
			overrides: map[string]string{"TLS_PQ_REQUIRED": "false"},
			wantErr:   config.ErrInsecureCloudConfig,
		},

		// --- WebSocketConfig ---
		{
			name:      "websocket plaintext ws:// user_facing",
			overrides: map[string]string{"WS_ENDPOINT": "ws://app.princesspink.example/chat/ws"},
			wantErr:   config.ErrInsecureCloudConfig,
		},
		{
			name: "websocket plaintext ws:// internal_data_transfer",
			overrides: map[string]string{
				"WS_CLASS":         "internal_data_transfer",
				"WS_ENDPOINT":      "ws://target.simulation.svc:8443/internal/ws",
				"WS_MTLS_ENABLED":  "true",
				"WS_TLS_CERT_FILE": "/mnt/certs/ws.crt",
				"WS_TLS_KEY_FILE":  "/mnt/certs/ws.key",
				"WS_TLS_CA_FILE":   "/mnt/certs/ca.crt",
			},
			wantErr: config.ErrInsecureCloudConfig,
		},
		{
			name: "websocket internal_data_transfer without mTLS",
			overrides: map[string]string{
				"WS_CLASS":        "internal_data_transfer",
				"WS_ENDPOINT":     "wss://target.simulation.svc:8443/internal/ws",
				"WS_MTLS_ENABLED": "false",
			},
			wantErr: config.ErrInsecureCloudConfig,
		},
		{
			name:      "websocket wildcard * AllowedOrigins",
			overrides: map[string]string{"WS_ALLOWED_ORIGINS": "*"},
			wantErr:   config.ErrInsecureCloudConfig,
		},
		{
			name:      "websocket subdomain wildcard AllowedOrigins",
			overrides: map[string]string{"WS_ALLOWED_ORIGINS": "https://*.princesspink.example"},
			wantErr:   config.ErrInsecureCloudConfig,
		},
		{
			name:      "websocket plaintext http:// AllowedOrigins",
			overrides: map[string]string{"WS_ALLOWED_ORIGINS": "http://app.princesspink.example"},
			wantErr:   config.ErrInsecureCloudConfig,
		},
		{
			name:      "websocket empty AllowedOrigins for user_facing",
			overrides: map[string]string{"WS_ALLOWED_ORIGINS": ""},
			wantErr:   config.ErrInsecureCloudConfig,
		},
		{
			name:      "websocket TLS disabled",
			overrides: map[string]string{"WS_TLS_ENABLED": "false"},
			wantErr:   config.ErrInsecureCloudConfig,
		},
		{
			name:      "websocket TLS 1.2 downgraded",
			overrides: map[string]string{"WS_TLS_MIN_VERSION": "1.2"},
			wantErr:   config.ErrInsecureCloudConfig,
		},
		{
			name:      "websocket TLSInsecureSkipVerify enabled",
			overrides: map[string]string{"WS_TLS_INSECURE_SKIP_VERIFY": "true"},
			wantErr:   config.ErrInsecureCloudConfig,
		},

		// --- PostgresConfig ---
		{
			name:      "postgres sslmode=disable",
			overrides: map[string]string{"DB_SSLMODE": "disable"},
			wantErr:   config.ErrInsecureCloudConfig,
		},
		{
			name:      "postgres sslmode=allow",
			overrides: map[string]string{"DB_SSLMODE": "allow"},
			wantErr:   config.ErrInsecureCloudConfig,
		},
		{
			name:      "postgres sslmode=prefer",
			overrides: map[string]string{"DB_SSLMODE": "prefer"},
			wantErr:   config.ErrInsecureCloudConfig,
		},
		{
			name:      "postgres sslmode=require",
			overrides: map[string]string{"DB_SSLMODE": "require"},
			wantErr:   config.ErrInsecureCloudConfig,
		},
		{
			name:      "postgres sslmode=verify-ca",
			overrides: map[string]string{"DB_SSLMODE": "verify-ca"},
			wantErr:   config.ErrInsecureCloudConfig,
		},
		{
			name:      "postgres URI DSN sslmode=require",
			overrides: map[string]string{"DB_DSN": buildTestPostgresURI("top-secret-pw", "sslmode=require")},
			wantErr:   config.ErrInsecureCloudConfig,
		},
		{
			name:      "postgres libpq DSN sslmode=disable",
			overrides: map[string]string{"DB_DSN": "host=pg.internal port=5432 user=app password='top-secret-pw' dbname=pp sslmode=disable"},
			wantErr:   config.ErrInsecureCloudConfig,
		},
		{
			name:      "postgres TLS 1.2 downgraded",
			overrides: map[string]string{"DB_TLS_MIN_VERSION": "1.2"},
			wantErr:   config.ErrInsecureCloudConfig,
		},
		{
			name:      "postgres DB_IO_METHOD=io_uring",
			overrides: map[string]string{"DB_IO_METHOD": "io_uring"},
			wantErr:   config.ErrUnsupportedPostgresIOMethod,
		},
		{
			name:      "postgres URI DSN options io_uring",
			overrides: map[string]string{"DB_DSN": buildTestPostgresURI("top-secret-pw", "sslmode=verify-full&options=-c%20io_method%3Dio_uring")},
			wantErr:   config.ErrUnsupportedPostgresIOMethod,
		},
		{
			name:      "postgres libpq DSN options io_uring",
			overrides: map[string]string{"DB_DSN": "host=pg.internal dbname=pp password='top-secret-pw' sslmode=verify-full options='-c io_method=io_uring'"},
			wantErr:   config.ErrUnsupportedPostgresIOMethod,
		},
		{
			name:      "postgres removed PG 18 DB_IO_WORKERS",
			overrides: map[string]string{"DB_IO_WORKERS": "4"},
			wantErr:   config.ErrUnsupportedPostgresParameter,
		},
		{
			name:      "postgres URI DSN query io_workers",
			overrides: map[string]string{"DB_DSN": buildTestPostgresURI("top-secret-pw", "sslmode=verify-full&io_workers=4")},
			wantErr:   config.ErrUnsupportedPostgresParameter,
		},
		{
			name:      "postgres URI DSN options io_workers",
			overrides: map[string]string{"DB_DSN": buildTestPostgresURI("top-secret-pw", "sslmode=verify-full&options=-c%20io_workers%3D4")},
			wantErr:   config.ErrUnsupportedPostgresParameter,
		},
		{
			name:      "postgres libpq DSN io_workers",
			overrides: map[string]string{"DB_DSN": "host=pg.internal dbname=pp password='top-secret-pw' sslmode=verify-full io_workers=4"},
			wantErr:   config.ErrUnsupportedPostgresParameter,
		},
		{
			name:      "postgres libpq DSN options io_workers",
			overrides: map[string]string{"DB_DSN": "host=pg.internal dbname=pp password='top-secret-pw' sslmode=verify-full options='-c io_workers=4'"},
			wantErr:   config.ErrUnsupportedPostgresParameter,
		},
		{
			name:      "postgres DB_IO_MIN_WORKERS greater than DB_IO_MAX_WORKERS",
			overrides: map[string]string{"DB_IO_MIN_WORKERS": "12", "DB_IO_MAX_WORKERS": "4"},
			wantErr:   config.ErrInvalidValue,
		},

		// --- NATSConfig ---
		{
			name:      "nats plaintext nats:// URL",
			overrides: map[string]string{"NATS_URL": "nats://nats-0.messaging.svc:4222"},
			wantErr:   config.ErrInsecureCloudConfig,
		},
		{
			name:      "nats cluster list with one plaintext ws:// URL",
			overrides: map[string]string{"NATS_URL": "tls://nats-0.messaging.svc:4222,ws://nats-1.messaging.svc:8080"},
			wantErr:   config.ErrInsecureCloudConfig,
		},
		{
			name:      "nats TLS disabled",
			overrides: map[string]string{"NATS_TLS_ENABLED": "false", "NATS_MTLS_ENABLED": "false"},
			wantErr:   config.ErrInsecureCloudConfig,
		},
		{
			name:      "nats mTLS disabled",
			overrides: map[string]string{"NATS_MTLS_ENABLED": "false"},
			wantErr:   config.ErrInsecureCloudConfig,
		},
		{
			name:      "nats TLS 1.2 downgraded",
			overrides: map[string]string{"NATS_TLS_MIN_VERSION": "1.2"},
			wantErr:   config.ErrInsecureCloudConfig,
		},
		{
			name:      "nats TLSInsecureSkipVerify enabled",
			overrides: map[string]string{"NATS_TLS_INSECURE_SKIP_VERIFY": "true"},
			wantErr:   config.ErrInsecureCloudConfig,
		},

		// --- TelemetryConfig ---
		{
			name:      "telemetry OTLP insecure flag enabled",
			overrides: map[string]string{"OTEL_EXPORTER_OTLP_INSECURE": "true", "OTEL_EXPORTER_OTLP_TLS_ENABLED": "false", "OTEL_EXPORTER_OTLP_MTLS_ENABLED": "false"},
			wantErr:   config.ErrInsecureCloudConfig,
		},
		{
			name:      "telemetry OTLP TLS disabled",
			overrides: map[string]string{"OTEL_EXPORTER_OTLP_TLS_ENABLED": "false", "OTEL_EXPORTER_OTLP_MTLS_ENABLED": "false"},
			wantErr:   config.ErrInsecureCloudConfig,
		},
		{
			name:      "telemetry OTLP mTLS disabled",
			overrides: map[string]string{"OTEL_EXPORTER_OTLP_MTLS_ENABLED": "false"},
			wantErr:   config.ErrInsecureCloudConfig,
		},
		{
			name:      "telemetry OTLP TLS 1.2 downgraded",
			overrides: map[string]string{"OTEL_EXPORTER_OTLP_TLS_MIN_VERSION": "1.2"},
			wantErr:   config.ErrInsecureCloudConfig,
		},
		{
			name:      "telemetry OTLP TLSInsecureSkipVerify enabled",
			overrides: map[string]string{"OTEL_EXPORTER_OTLP_TLS_INSECURE_SKIP_VERIFY": "true"},
			wantErr:   config.ErrInsecureCloudConfig,
		},
		{
			name:      "telemetry OTLP plaintext http:// endpoint",
			overrides: map[string]string{"OTEL_EXPORTER_OTLP_ENDPOINT": "http://otel-collector.observability.svc:4317"},
			wantErr:   config.ErrInsecureCloudConfig,
		},
		{
			name:      "telemetry OTLP plaintext grpc:// endpoint",
			overrides: map[string]string{"OTEL_EXPORTER_OTLP_ENDPOINT": "grpc://otel-collector.observability.svc:4317"},
			wantErr:   config.ErrInsecureCloudConfig,
		},
		{
			name:      "telemetry metrics TLS disabled",
			overrides: map[string]string{"TELEMETRY_METRICS_TLS_ENABLED": "false"},
			wantErr:   config.ErrInsecureCloudConfig,
		},

		// --- LogConfig & SQLiteConfig ---
		{
			name:      "log format text in cloud",
			overrides: map[string]string{"LOG_FORMAT": "text"},
			wantErr:   config.ErrInvalidValue,
		},
		{
			name:      "sqlite plaintext http:// blob endpoint",
			overrides: map[string]string{"SQLITE_BLOB_ENDPOINT": "http://stprincesspink.blob.core.windows.net"},
			wantErr:   config.ErrInsecureCloudConfig,
		},

		// --- SysAdminAzureConfig ---
		{
			name:      "sysadmin local_mock provider",
			overrides: map[string]string{"SYSADMIN_AZURE_PROVIDER": "local_mock"},
			wantErr:   config.ErrInsecureCloudConfig,
		},
		{
			name:      "sysadmin local_docker provider",
			overrides: map[string]string{"SYSADMIN_AZURE_PROVIDER": "local_docker"},
			wantErr:   config.ErrInsecureCloudConfig,
		},
		{
			name:      "sysadmin local_mock auth mode",
			overrides: map[string]string{"SYSADMIN_AZURE_AUTH_MODE": "local_mock"},
			wantErr:   config.ErrInsecureCloudConfig,
		},
		{
			name:      "sysadmin client_secret auth mode",
			overrides: map[string]string{"SYSADMIN_AZURE_AUTH_MODE": "client_secret"},
			wantErr:   config.ErrInsecureCloudConfig,
		},
		{
			name:      "sysadmin static_secret auth mode",
			overrides: map[string]string{"SYSADMIN_AZURE_AUTH_MODE": "static_secret"},
			wantErr:   config.ErrInsecureCloudConfig,
		},
		{
			name:      "sysadmin plaintext static client secret set",
			overrides: map[string]string{"SYSADMIN_AZURE_CLIENT_SECRET": "top-secret-azure-client-secret"},
			wantErr:   config.ErrInsecureCloudConfig,
		},
		{
			name:      "sysadmin REQUIRE_ADMIN_MFA disabled",
			overrides: map[string]string{"REQUIRE_ADMIN_MFA": "false"},
			wantErr:   config.ErrInsecureCloudConfig,
		},
		{
			name:      "sysadmin missing resource group",
			overrides: map[string]string{"SYSADMIN_AZURE_RESOURCE_GROUP": ""},
			wantErr:   config.ErrInsecureCloudConfig,
		},
		{
			name:      "sysadmin service_principal_cert missing cert file",
			overrides: map[string]string{"SYSADMIN_AZURE_AUTH_MODE": "service_principal_cert", "SYSADMIN_AZURE_CLIENT_CERT_FILE": ""},
			wantErr:   config.ErrInsecureCloudConfig,
		},
	}

	for _, env := range cloudEnvs {
		for _, tc := range permutations {
			t.Run(env.String()+"/"+tc.name, func(t *testing.T) {
				setValidCloudEnv(t, env, "")
				for k, v := range tc.overrides {
					t.Setenv(k, v)
				}

				_, err := config.Load[fullPlatformConfig](context.Background())
				if err == nil {
					t.Fatalf("expected fail-fast error %v in %s, got nil", tc.wantErr, env)
				}
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("error = %v, want errors.Is(..., %v)", err, tc.wantErr)
				}
				// Verify sensitive values never leak into validation errors.
				for _, leaked := range []string{"top-secret-pw", "top-secret-azure-client-secret"} {
					if strings.Contains(err.Error(), leaked) {
						t.Fatalf("validation error leaked secret %q: %v", leaked, err)
					}
				}
			})
		}
	}
}

func TestCloudFailFastInternalWebSocketValid(t *testing.T) {
	for _, env := range cloudEnvs {
		t.Run(env.String(), func(t *testing.T) {
			t.Setenv("ENVIRONMENT", env.String())
			t.Setenv("WS_CLASS", "internal_data_transfer")
			t.Setenv("WS_ENDPOINT", "wss://sim-ejaculation.simulation.svc:8443/internal/ws")
			t.Setenv("WS_TLS_ENABLED", "true")
			t.Setenv("WS_MTLS_ENABLED", "true")
			t.Setenv("WS_TLS_MIN_VERSION", "1.3")
			t.Setenv("WS_TLS_CERT_FILE", "/mnt/certs/ws.crt")
			t.Setenv("WS_TLS_KEY_FILE", "/mnt/certs/ws.key")
			t.Setenv("WS_TLS_CA_FILE", "/mnt/certs/ca.crt")

			cfg, err := config.Load[config.WebSocketConfig](context.Background())
			if err != nil {
				t.Fatalf("Load[WebSocketConfig](%s) unexpected error: %v", env, err)
			}
			if cfg.Class != config.WebSocketClassInternalDataTransfer {
				t.Fatalf("Class = %q, want internal_data_transfer", cfg.Class)
			}
		})
	}
}

func TestStandaloneValidateCloudTLSAndIoUring(t *testing.T) {
	pg := config.PostgresConfig{
		Host:          "pg.internal",
		Port:          5432,
		Database:      "pp",
		AuthMode:      "entra_id",
		SSLMode:       "verify-full",
		TLSMinVersion: "1.3",
		IOMethod:      "io_uring",
	}
	if err := config.ValidateCloudTLS(pg, config.EnvironmentProd); !errors.Is(err, config.ErrUnsupportedPostgresIOMethod) {
		t.Fatalf("ValidateCloudTLS(io_uring) = %v, want ErrUnsupportedPostgresIOMethod", err)
	}

	pgRemovedWorkers := config.PostgresConfig{
		Host:                "pg.internal",
		Port:                5432,
		Database:            "pp",
		AuthMode:            "entra_id",
		SSLMode:             "verify-full",
		TLSMinVersion:       "1.3",
		IOMethod:            "worker",
		DeprecatedIOWorkers: "4",
	}
	if err := config.ValidateCloudTLS(pgRemovedWorkers, config.EnvironmentProd); !errors.Is(err, config.ErrUnsupportedPostgresParameter) {
		t.Fatalf("ValidateCloudTLS(io_workers) = %v, want ErrUnsupportedPostgresParameter", err)
	}

	if err := config.ValidateCloudTLS(nil, config.EnvironmentProd); !errors.Is(err, config.ErrInvalidTarget) {
		t.Fatalf("ValidateCloudTLS(nil) = %v, want ErrInvalidTarget", err)
	}
	var nilPtr *config.PostgresConfig
	if err := config.ValidateCloudTLS(nilPtr, config.EnvironmentProd); !errors.Is(err, config.ErrInvalidTarget) {
		t.Fatalf("ValidateCloudTLS(nilPtr) = %v, want ErrInvalidTarget", err)
	}
	if err := config.ValidateCloudTLS(pg, "invalid"); !errors.Is(err, config.ErrInvalidValue) {
		t.Fatalf("ValidateCloudTLS(invalid env) = %v, want ErrInvalidValue", err)
	}
}

func TestBlockValidationEdgeCases(t *testing.T) {
	t.Run("EcoModeConfig rejects ENABLED=true with PROFILE=OFF", func(t *testing.T) {
		t.Setenv("ECO_MODE_ENABLED", "true")
		t.Setenv("ECO_MODE_PROFILE", "OFF")
		_, err := config.Load[config.EcoModeConfig](context.Background())
		if !errors.Is(err, config.ErrInvalidValue) {
			t.Fatalf("error = %v, want ErrInvalidValue", err)
		}
	})

	t.Run("EcoModeConfig rejects non-positive lag and cooldown", func(t *testing.T) {
		t.Setenv("ECO_STATS_MAX_BACKLOG_LAG", "0")
		t.Setenv("ECO_MODE_IDLE_COOLDOWN", "-1s")
		_, err := config.Load[config.EcoModeConfig](context.Background())
		if !errors.Is(err, config.ErrInvalidValue) {
			t.Fatalf("error = %v, want ErrInvalidValue", err)
		}
	})

	t.Run("ServerConfig rejects out-of-range ports and non-positive timeouts", func(t *testing.T) {
		t.Setenv("SERVER_HTTP_PORT", "70000")
		t.Setenv("SERVER_READ_TIMEOUT", "0s")
		_, err := config.Load[config.ServerConfig](context.Background())
		if !errors.Is(err, config.ErrInvalidValue) {
			t.Fatalf("error = %v, want ErrInvalidValue", err)
		}
	})

	t.Run("PostgresConfig rejects MinConns > MaxConns and malformed DSN", func(t *testing.T) {
		t.Setenv("DB_POOL_MIN_CONNS", "20")
		t.Setenv("DB_POOL_MAX_CONNS", "10")
		t.Setenv("DB_DSN", "host='unterminated")
		_, err := config.Load[config.PostgresConfig](context.Background())
		if !errors.Is(err, config.ErrInvalidValue) {
			t.Fatalf("error = %v, want ErrInvalidValue", err)
		}
	})

	t.Run("PostgresConfig rejects io_uring even in local mode", func(t *testing.T) {
		t.Setenv("ENVIRONMENT", "local")
		t.Setenv("DB_IO_METHOD", "io_uring")
		_, err := config.Load[config.PostgresConfig](context.Background())
		if !errors.Is(err, config.ErrUnsupportedPostgresIOMethod) {
			t.Fatalf("error = %v, want ErrUnsupportedPostgresIOMethod", err)
		}
	})

	t.Run("PostgresConfig supports PG 19 io_min_workers/io_max_workers and rejects removed io_workers", func(t *testing.T) {
		t.Setenv("ENVIRONMENT", "local")
		t.Setenv("DB_IO_METHOD", "worker")
		t.Setenv("DB_IO_MIN_WORKERS", "2")
		t.Setenv("DB_IO_MAX_WORKERS", "8")
		t.Setenv("DB_DSN", buildTestPostgresURI("local-pw", "sslmode=disable&options=-c%20io_min_workers%3D2%20-c%20io_max_workers%3D8"))

		cfg, err := config.Load[config.PostgresConfig](context.Background())
		if err != nil {
			t.Fatalf("valid PG 19 worker config unexpected error: %v", err)
		}
		if cfg.IOMinWorkers != 2 || cfg.IOMaxWorkers != 8 {
			t.Fatalf("IOMinWorkers/IOMaxWorkers = (%d, %d), want (2, 8)", cfg.IOMinWorkers, cfg.IOMaxWorkers)
		}

		// Removed PG 18 DB_IO_WORKERS fails fast even in local mode.
		t.Setenv("DB_IO_WORKERS", "4")
		if _, workersErr := config.Load[config.PostgresConfig](context.Background()); !errors.Is(workersErr, config.ErrUnsupportedPostgresParameter) {
			t.Fatalf("DB_IO_WORKERS error = %v, want ErrUnsupportedPostgresParameter", workersErr)
		}
		t.Setenv("DB_IO_WORKERS", "")

		// Invalid worker bounds in DSN options fail fast without leaking DSN password.
		t.Setenv("DB_DSN", buildTestPostgresURI("super-secret-dsn-pw", "sslmode=disable&options=-c%20io_min_workers%3D16%20-c%20io_max_workers%3D4"))
		_, dsnErr := config.Load[config.PostgresConfig](context.Background())
		if !errors.Is(dsnErr, config.ErrInvalidValue) {
			t.Fatalf("invalid DSN worker bounds error = %v, want ErrInvalidValue", dsnErr)
		}
		if strings.Contains(dsnErr.Error(), "super-secret-dsn-pw") {
			t.Fatalf("DSN validation error leaked password: %v", dsnErr)
		}

		// Non-positive DB_IO_MIN_WORKERS / DB_IO_MAX_WORKERS fail fast.
		t.Setenv("DB_DSN", "")
		t.Setenv("DB_IO_MIN_WORKERS", "0")
		t.Setenv("DB_IO_MAX_WORKERS", "0")
		if _, zeroErr := config.Load[config.PostgresConfig](context.Background()); !errors.Is(zeroErr, config.ErrInvalidValue) {
			t.Fatalf("zero worker bounds error = %v, want ErrInvalidValue", zeroErr)
		}
	})

	t.Run("LogConfig SlogLevel maps all valid levels", func(t *testing.T) {
		for _, lvl := range []string{"debug", "INFO", "Warn", "ERROR"} {
			cfg := config.LogConfig{Level: lvl, Format: "json"}
			if _, err := cfg.SlogLevel(); err != nil {
				t.Fatalf("SlogLevel(%q) unexpected error: %v", lvl, err)
			}
		}
		if _, err := (config.LogConfig{Level: "TRACE"}).SlogLevel(); !errors.Is(err, config.ErrInvalidValue) {
			t.Fatalf("SlogLevel(TRACE) = %v, want ErrInvalidValue", err)
		}
	})

	t.Run("SQLiteConfig rejects NUL byte path and invalid journal mode", func(t *testing.T) {
		lookup := func(key string) (string, bool) {
			switch key {
			case "SQLITE_DATA_DIR":
				return "/var/data\x00bad", true
			case "SQLITE_JOURNAL_MODE":
				return "INVALID", true
			default:
				return "", false
			}
		}
		_, err := config.LoadWithOptions[config.SQLiteConfig](context.Background(), config.WithLookupEnv(lookup))
		if !errors.Is(err, config.ErrInvalidValue) {
			t.Fatalf("error = %v, want ErrInvalidValue", err)
		}
	})

	t.Run("TelemetryConfig accepts bare host:port and rejects out-of-range sample ratio", func(t *testing.T) {
		t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", "otel-collector.observability.svc:4317")
		t.Setenv("OTEL_TRACE_SAMPLE_RATIO", "0.25")
		if _, err := config.Load[config.TelemetryConfig](context.Background()); err != nil {
			t.Fatalf("valid TelemetryConfig unexpected error: %v", err)
		}

		t.Setenv("OTEL_TRACE_SAMPLE_RATIO", "1.5")
		if _, err := config.Load[config.TelemetryConfig](context.Background()); !errors.Is(err, config.ErrInvalidValue) {
			t.Fatalf("error = %v, want ErrInvalidValue", err)
		}
	})

	t.Run("WebSocketConfig rejects origin with path", func(t *testing.T) {
		t.Setenv("WS_ALLOWED_ORIGINS", "https://app.princesspink.example/chat")
		_, err := config.Load[config.WebSocketConfig](context.Background())
		if !errors.Is(err, config.ErrInvalidValue) {
			t.Fatalf("error = %v, want ErrInvalidValue", err)
		}
	})

	t.Run("SysAdminAzureConfig rejects static secret loaded via *_FILE in cloud", func(t *testing.T) {
		dir := t.TempDir()
		secretFile := writeTempSecretFile(t, dir, "azure-secret", "forbidden-static-secret\n")
		setValidCloudEnv(t, config.EnvironmentProd, "")
		t.Setenv("SYSADMIN_AZURE_CLIENT_SECRET_FILE", secretFile)

		_, err := config.Load[config.SysAdminAzureConfig](context.Background())
		if !errors.Is(err, config.ErrInsecureCloudConfig) {
			t.Fatalf("error = %v, want ErrInsecureCloudConfig", err)
		}
		if strings.Contains(err.Error(), "forbidden-static-secret") {
			t.Fatalf("error leaked secret: %v", err)
		}
	})

	t.Run("ServiceInfo rejects whitespace name and invalid environment", func(t *testing.T) {
		if err := (config.ServiceInfo{Name: "bad name", Namespace: "ns", Environment: config.EnvironmentLocal}).Validate(); !errors.Is(err, config.ErrInvalidValue) {
			t.Fatalf("whitespace name err = %v, want ErrInvalidValue", err)
		}
		if err := (config.ServiceInfo{Name: "", Namespace: "", Environment: "bad"}).Validate(); !errors.Is(err, config.ErrMissingRequired) {
			t.Fatalf("empty name err = %v, want ErrMissingRequired", err)
		}
	})

	t.Run("ServerConfig rejects TLS cert/key/CA inconsistencies and TLS 1.0", func(t *testing.T) {
		t.Setenv("SERVER_TLS_ENABLED", "true")
		t.Setenv("SERVER_MTLS_ENABLED", "true")
		t.Setenv("SERVER_TLS_MIN_VERSION", "1.0")
		t.Setenv("SERVER_GRPC_PORT", "0")
		t.Setenv("SERVER_ADMIN_PORT", "70000")
		t.Setenv("SERVER_READ_HEADER_TIMEOUT", "0s")
		t.Setenv("SERVER_WRITE_TIMEOUT", "-1s")
		t.Setenv("SERVER_IDLE_TIMEOUT", "0s")
		t.Setenv("SERVER_SHUTDOWN_TIMEOUT", "0s")

		_, err := config.Load[config.ServerConfig](context.Background())
		if !errors.Is(err, config.ErrInvalidValue) {
			t.Fatalf("error = %v, want ErrInvalidValue", err)
		}
	})

	t.Run("WebSocketConfig rejects invalid class, bounds, endpoint, and mismatched cert/key", func(t *testing.T) {
		t.Setenv("WS_CLASS", "unknown_class")
		if _, err := config.Load[config.WebSocketConfig](context.Background()); !errors.Is(err, config.ErrInvalidValue) {
			t.Fatalf("invalid WS_CLASS err = %v, want ErrInvalidValue", err)
		}

		t.Setenv("WS_CLASS", "user_facing")
		t.Setenv("WS_ENDPOINT", "http://not-a-ws-url")
		t.Setenv("WS_MAX_MESSAGE_BYTES", "0")
		t.Setenv("WS_READ_TIMEOUT", "0s")
		t.Setenv("WS_WRITE_TIMEOUT", "0s")
		t.Setenv("WS_PING_INTERVAL", "0s")
		t.Setenv("WS_PONG_TIMEOUT", "0s")
		t.Setenv("WS_MAX_CONNECTIONS_PER_USER", "0")
		t.Setenv("WS_TLS_CERT_FILE", "/mnt/only-cert.pem")
		t.Setenv("WS_MTLS_ENABLED", "true")
		if _, err := config.Load[config.WebSocketConfig](context.Background()); !errors.Is(err, config.ErrInvalidValue) {
			t.Fatalf("invalid WebSocketConfig err = %v, want ErrInvalidValue", err)
		}
	})

	t.Run("PostgresConfig handles DB_DSN_FILE, escaped libpq quotes, and rejects invalid enums", func(t *testing.T) {
		dir := t.TempDir()
		dsnFile := writeTempSecretFile(t, dir, "pg-dsn", `host=pg.internal port=5432 dbname=pp user=app password='p\'w\\1' sslmode=verify-full`+"\n")
		t.Setenv("ENVIRONMENT", "prod")
		t.Setenv("DB_DSN_FILE", dsnFile)
		t.Setenv("DB_SSLMODE", "verify-full")

		cfg, err := config.Load[config.PostgresConfig](context.Background())
		if err != nil {
			t.Fatalf("valid DB_DSN_FILE unexpected error: %v", err)
		}
		if cfg.DSN.String() != config.RedactedValue {
			t.Fatalf("DB_DSN must be redacted")
		}

		t.Setenv("ENVIRONMENT", "local")
		t.Setenv("DB_DSN_FILE", "")
		t.Setenv("DB_DSN", "postgres://:bad")
		t.Setenv("DB_AUTH_MODE", "kerberos")
		t.Setenv("DB_SSLMODE", "bogus")
		t.Setenv("DB_IO_METHOD", "magic")
		t.Setenv("DB_POOL_MIN_CONNS", "-1")
		t.Setenv("DB_POOL_MAX_CONNS", "0")
		t.Setenv("DB_POOL_MAX_CONN_LIFETIME", "0s")
		t.Setenv("DB_POOL_MAX_CONN_IDLE_TIME", "0s")
		t.Setenv("DB_POOL_HEALTH_CHECK_PERIOD", "0s")
		t.Setenv("DB_CONNECT_TIMEOUT", "0s")
		if _, invalidErr := config.Load[config.PostgresConfig](context.Background()); !errors.Is(invalidErr, config.ErrInvalidValue) {
			t.Fatalf("invalid PostgresConfig err = %v, want ErrInvalidValue", invalidErr)
		}
	})

	t.Run("NATSConfig handles NATS_TOKEN_FILE and rejects invalid URLs and bounds", func(t *testing.T) {
		dir := t.TempDir()
		tokFile := writeTempSecretFile(t, dir, "nats-tok", "nats-secret-tok\n")
		t.Setenv("NATS_TOKEN_FILE", tokFile)

		cfg, err := config.Load[config.NATSConfig](context.Background())
		if err != nil {
			t.Fatalf("valid NATSConfig unexpected error: %v", err)
		}
		if cfg.Token.Expose() != "nats-secret-tok" || cfg.Token.String() != config.RedactedValue {
			t.Fatalf("NATS Token resolution/redaction mismatch")
		}

		t.Setenv("NATS_URL", "http://wrong-scheme:4222")
		t.Setenv("NATS_CONNECT_TIMEOUT", "0s")
		t.Setenv("NATS_RECONNECT_WAIT", "0s")
		t.Setenv("NATS_DRAIN_TIMEOUT", "0s")
		t.Setenv("NATS_MAX_RECONNECTS", "-2")
		t.Setenv("NATS_MTLS_ENABLED", "true")
		if _, invalidErr := config.Load[config.NATSConfig](context.Background()); !errors.Is(invalidErr, config.ErrInvalidValue) {
			t.Fatalf("invalid NATSConfig err = %v, want ErrInvalidValue", invalidErr)
		}
	})

	t.Run("TelemetryConfig rejects invalid endpoint schemes, bad ports, and conflicting flags", func(t *testing.T) {
		t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", "ftp://collector:4317")
		t.Setenv("OTEL_EXPORTER_OTLP_INSECURE", "true")
		t.Setenv("OTEL_EXPORTER_OTLP_TLS_ENABLED", "true")
		t.Setenv("OTEL_EXPORTER_OTLP_MTLS_ENABLED", "true")
		t.Setenv("TELEMETRY_ADMIN_PORT", "0")
		t.Setenv("TELEMETRY_SHUTDOWN_TIMEOUT", "0s")
		if _, err := config.Load[config.TelemetryConfig](context.Background()); !errors.Is(err, config.ErrInvalidValue) {
			t.Fatalf("invalid TelemetryConfig err = %v, want ErrInvalidValue", err)
		}

		t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", "collector:99999")
		t.Setenv("OTEL_EXPORTER_OTLP_INSECURE", "false")
		t.Setenv("OTEL_EXPORTER_OTLP_TLS_ENABLED", "false")
		t.Setenv("OTEL_EXPORTER_OTLP_MTLS_ENABLED", "false")
		t.Setenv("TELEMETRY_ADMIN_PORT", "9090")
		t.Setenv("TELEMETRY_SHUTDOWN_TIMEOUT", "5s")
		if _, err := config.Load[config.TelemetryConfig](context.Background()); !errors.Is(err, config.ErrInvalidValue) {
			t.Fatalf("invalid OTLP port err = %v, want ErrInvalidValue", err)
		}
	})

	t.Run("SysAdminAzureConfig rejects unknown provider/auth mode and missing cloud IDs", func(t *testing.T) {
		t.Setenv("SYSADMIN_AZURE_PROVIDER", "aws")
		if _, err := config.Load[config.SysAdminAzureConfig](context.Background()); !errors.Is(err, config.ErrInvalidValue) {
			t.Fatalf("invalid provider err = %v, want ErrInvalidValue", err)
		}

		t.Setenv("SYSADMIN_AZURE_PROVIDER", "azure")
		t.Setenv("SYSADMIN_AZURE_AUTH_MODE", "magic")
		if _, err := config.Load[config.SysAdminAzureConfig](context.Background()); !errors.Is(err, config.ErrInvalidValue) {
			t.Fatalf("invalid auth mode err = %v, want ErrInvalidValue", err)
		}

		t.Setenv("ENVIRONMENT", "prod")
		t.Setenv("SYSADMIN_AZURE_AUTH_MODE", "workload_identity")
		t.Setenv("REQUIRE_ADMIN_MFA", "true")
		if _, err := config.Load[config.SysAdminAzureConfig](context.Background()); !errors.Is(err, config.ErrInsecureCloudConfig) {
			t.Fatalf("missing cloud IDs err = %v, want ErrInsecureCloudConfig", err)
		}
	})

	t.Run("SQLiteConfig and EcoModeConfig reject invalid enum and URL inputs", func(t *testing.T) {
		t.Setenv("SQLITE_SYNCHRONOUS", "BOGUS")
		t.Setenv("SQLITE_BUSY_TIMEOUT", "0s")
		t.Setenv("SQLITE_BLOB_ENDPOINT", "ftp://not-http")
		if _, err := config.Load[config.SQLiteConfig](context.Background()); !errors.Is(err, config.ErrInvalidValue) {
			t.Fatalf("invalid SQLiteConfig err = %v, want ErrInvalidValue", err)
		}

		t.Setenv("ECO_MODE_PROFILE", "ULTRA")
		if _, err := config.Load[config.EcoModeConfig](context.Background()); !errors.Is(err, config.ErrInvalidValue) {
			t.Fatalf("invalid EcoModeProfile err = %v, want ErrInvalidValue", err)
		}
	})
}
