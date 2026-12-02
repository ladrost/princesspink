// SPDX-License-Identifier: BSD-3-Clause

package config_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ladrost/princesspink/libs/config"
)

func writeTempSecretFile(t *testing.T, dir, name, content string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write temp secret file %s: %v", path, err)
	}
	return path
}

func TestLoadTypedFieldsAndDefaults(t *testing.T) {
	type customConfig struct {
		Service  config.ServiceInfo
		Enabled  bool          `env:"TEST_ENABLED" default:"true"`
		Count    int           `env:"TEST_COUNT" default:"42"`
		Count32  int32         `env:"TEST_COUNT32" default:"7"`
		Limit    uint64        `env:"TEST_LIMIT" default:"1024"`
		Ratio    float64       `env:"TEST_RATIO" default:"0.25"`
		Timeout  time.Duration `env:"TEST_TIMEOUT" default:"15s"`
		Tags     []string      `env:"TEST_TAGS" default:"alpha, beta , ,gamma"`
		Custom   []string      `env:"TEST_CUSTOM_SEP" envSeparator:";" default:"one; two"`
		Optional *int          `env:"TEST_OPTIONAL_INT"`
		Present  *string       `env:"TEST_PRESENT_PTR" default:"hello"`
		Ignored  string        `env:"-"`
		unexp    string
	}

	t.Setenv("SERVICE_NAME", "user-admin")
	t.Setenv("ENVIRONMENT", "local")
	t.Setenv("TEST_COUNT", "99")
	t.Setenv("TEST_TIMEOUT", "45s")

	cfg, err := config.Load[customConfig](context.Background())
	if err != nil {
		t.Fatalf("Load() unexpected error: %v", err)
	}
	if cfg.Service.Name != "user-admin" || cfg.Service.Environment != config.EnvironmentLocal {
		t.Fatalf("Service = %+v", cfg.Service)
	}
	if !cfg.Enabled || cfg.Count != 99 || cfg.Count32 != 7 || cfg.Limit != 1024 || cfg.Ratio != 0.25 {
		t.Fatalf("scalar mismatch: %+v", cfg)
	}
	if cfg.Timeout != 45*time.Second {
		t.Fatalf("Timeout = %s, want 45s", cfg.Timeout)
	}
	if len(cfg.Tags) != 3 || cfg.Tags[0] != "alpha" || cfg.Tags[1] != "beta" || cfg.Tags[2] != "gamma" {
		t.Fatalf("Tags = %#v", cfg.Tags)
	}
	if len(cfg.Custom) != 2 || cfg.Custom[0] != "one" || cfg.Custom[1] != "two" {
		t.Fatalf("Custom = %#v", cfg.Custom)
	}
	if cfg.Optional != nil {
		t.Fatalf("Optional = %v, want nil", *cfg.Optional)
	}
	if cfg.Present == nil || *cfg.Present != "hello" {
		t.Fatalf("Present = %v, want hello", cfg.Present)
	}
	if cfg.Ignored != "" || cfg.unexp != "" {
		t.Fatalf("Ignored/unexp unexpectedly modified: %q / %q", cfg.Ignored, cfg.unexp)
	}
}

func TestLoadSecretFileIndirectionAndPrecedence(t *testing.T) {
	type secretAppConfig struct {
		Service        config.ServiceInfo
		DBPassword     config.Secret `env:"DB_PASSWORD" required:"true"`
		JWTSigningKey  config.Secret `env:"JWT_SIGNING_KEY" required:"true"`
		BootstrapEmail string        `env:"BOOTSTRAP_ADMIN_EMAIL" required:"true"`
		NATSToken      config.Secret `env:"NATS_TOKEN"`
	}

	dir := t.TempDir()
	dbPassFile := writeTempSecretFile(t, dir, "db-password", "  csi-db-pass-123\r\n")
	jwtKeyFile := writeTempSecretFile(t, dir, "jwt-key", "\ned25519-private-key-material\n")
	emailFile := writeTempSecretFile(t, dir, "bootstrap-email", "admin@princesspink.example\n")

	// Symlink mirrors AKS Secrets Store CSI / Kubernetes Secret volume mounts.
	jwtSymlink := filepath.Join(dir, "jwt-key-link")
	if err := os.Symlink(jwtKeyFile, jwtSymlink); err != nil {
		t.Fatalf("create symlink: %v", err)
	}

	t.Setenv("SERVICE_NAME", "user-admin")
	t.Setenv("DB_PASSWORD", "stale-plaintext-value-must-lose-to-file")
	t.Setenv("DB_PASSWORD_FILE", dbPassFile)
	t.Setenv("JWT_SIGNING_KEY_FILE", jwtSymlink)
	t.Setenv("BOOTSTRAP_ADMIN_EMAIL_FILE", emailFile)
	// Empty *_FILE falls back to direct env cleanly (Helm/Compose pattern).
	t.Setenv("NATS_TOKEN_FILE", "")
	t.Setenv("NATS_TOKEN", "local-nats-token")

	cfg, err := config.Load[secretAppConfig](context.Background())
	if err != nil {
		t.Fatalf("Load() unexpected error: %v", err)
	}

	if got := cfg.DBPassword.Expose(); got != "csi-db-pass-123" {
		t.Fatalf("DBPassword = %q, want %q", got, "csi-db-pass-123")
	}
	if got := cfg.JWTSigningKey.Expose(); got != "ed25519-private-key-material" {
		t.Fatalf("JWTSigningKey = %q, want %q", got, "ed25519-private-key-material")
	}
	if cfg.BootstrapEmail != "admin@princesspink.example" {
		t.Fatalf("BootstrapEmail = %q, want %q", cfg.BootstrapEmail, "admin@princesspink.example")
	}
	if got := cfg.NATSToken.Expose(); got != "local-nats-token" {
		t.Fatalf("NATSToken = %q, want %q", got, "local-nats-token")
	}
}

func TestLoadSecretFileErrors(t *testing.T) {
	type cfgWithSecret struct {
		Secret config.Secret `env:"APP_SECRET" required:"true"`
	}

	dir := t.TempDir()
	emptyFile := writeTempSecretFile(t, dir, "empty", "   \n\t\r\n")
	largeFile := writeTempSecretFile(t, dir, "large", strings.Repeat("a", 64))

	cases := []struct {
		name    string
		path    string
		maxSize int64
		wantErr error
	}{
		{
			name:    "nonexistent file",
			path:    filepath.Join(dir, "missing-secret"),
			wantErr: config.ErrSecretFile,
		},
		{
			name:    "directory path",
			path:    dir,
			wantErr: config.ErrSecretFile,
		},
		{
			name:    "whitespace-only file",
			path:    emptyFile,
			wantErr: config.ErrSecretFile,
		},
		{
			name:    "path with NUL byte",
			path:    filepath.Join(dir, "bad\x00path"),
			wantErr: config.ErrSecretFile,
		},
		{
			name:    "exceeds max secret file size",
			path:    largeFile,
			maxSize: 32,
			wantErr: config.ErrSecretFile,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			lookup := func(key string) (string, bool) {
				if key == "APP_SECRET_FILE" {
					return tc.path, true
				}
				return "", false
			}
			opts := []config.Option{config.WithLookupEnv(lookup)}
			if tc.maxSize > 0 {
				opts = append(opts, config.WithMaxSecretFileBytes(tc.maxSize))
			}

			_, err := config.LoadWithOptions[cfgWithSecret](context.Background(), opts...)
			if err == nil {
				t.Fatalf("expected error %v, got nil", tc.wantErr)
			}
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("error = %v, want errors.Is(..., %v)", err, tc.wantErr)
			}
		})
	}
}

func TestLoadNeverImplicitlyReadsDotEnv(t *testing.T) {
	dir := t.TempDir()
	dotEnvPath := filepath.Join(dir, ".env")
	if err := os.WriteFile(dotEnvPath, []byte("SERVICE_NAME=leaked-from-dotenv\nAPP_TOKEN=from-dotenv\n"), 0o600); err != nil {
		t.Fatalf("write .env: %v", err)
	}
	t.Chdir(dir)

	type dotEnvTestCfg struct {
		Service config.ServiceInfo
		Token   config.Secret `env:"APP_TOKEN"`
	}

	// Ensure SERVICE_NAME is not set in process env.
	t.Setenv("SERVICE_NAME", "")
	t.Setenv("APP_TOKEN", "")

	_, err := config.Load[dotEnvTestCfg](context.Background())
	if !errors.Is(err, config.ErrMissingRequired) {
		t.Fatalf("expected ErrMissingRequired ignoring .env file, got: %v", err)
	}
}

func TestLoadEnvPrefixAndNestedPointers(t *testing.T) {
	type dbPair struct {
		Primary config.PostgresConfig
		Replica config.PostgresConfig `envPrefix:"REPLICA_"`
		OptLog  *config.LogConfig     `envPrefix:"AUDIT_"`
	}

	t.Setenv("DB_HOST", "pg-primary.local")
	t.Setenv("DB_SSLMODE", "disable")
	t.Setenv("REPLICA_DB_HOST", "pg-replica.local")
	t.Setenv("REPLICA_DB_PORT", "5433")
	t.Setenv("REPLICA_DB_SSLMODE", "disable")
	t.Setenv("AUDIT_LOG_LEVEL", "WARN")

	cfg, err := config.Load[dbPair](context.Background())
	if err != nil {
		t.Fatalf("Load() unexpected error: %v", err)
	}
	if cfg.Primary.Host != "pg-primary.local" || cfg.Primary.Port != 5432 {
		t.Fatalf("Primary = %+v", cfg.Primary)
	}
	if cfg.Replica.Host != "pg-replica.local" || cfg.Replica.Port != 5433 {
		t.Fatalf("Replica = %+v", cfg.Replica)
	}
	if cfg.OptLog == nil || cfg.OptLog.Level != "WARN" {
		t.Fatalf("OptLog = %+v, want WARN", cfg.OptLog)
	}
}

func TestLoadWithGlobalPrefixOption(t *testing.T) {
	type simpleCfg struct {
		Port int `env:"PORT" required:"true"`
	}

	envMap := map[string]string{
		"APP_PORT": "8081",
	}
	cfg, err := config.LoadWithOptions[simpleCfg](
		context.Background(),
		config.WithPrefix("APP_"),
		config.WithLookupEnv(func(key string) (string, bool) {
			v, ok := envMap[key]
			return v, ok
		}),
	)
	if err != nil {
		t.Fatalf("LoadWithOptions() unexpected error: %v", err)
	}
	if cfg.Port != 8081 {
		t.Fatalf("Port = %d, want 8081", cfg.Port)
	}
}

func TestLoadContextAndTargetErrors(t *testing.T) {
	t.Run("non-struct target fails", func(t *testing.T) {
		_, err := config.Load[int](context.Background())
		if !errors.Is(err, config.ErrInvalidTarget) {
			t.Fatalf("error = %v, want ErrInvalidTarget", err)
		}
		_, ptrErr := config.Load[*config.LogConfig](context.Background())
		if !errors.Is(ptrErr, config.ErrInvalidTarget) {
			t.Fatalf("error = %v, want ErrInvalidTarget", ptrErr)
		}
	})

	t.Run("canceled context fails fast", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()

		_, err := config.Load[config.LogConfig](ctx)
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("error = %v, want context.Canceled", err)
		}
	})

	t.Run("invalid parse values fail with ErrInvalidValue", func(t *testing.T) {
		type badTypes struct {
			Flag     bool          `env:"BAD_BOOL"`
			Num      int           `env:"BAD_INT"`
			UNum     uint          `env:"BAD_UINT"`
			FloatVal float64       `env:"BAD_FLOAT"`
			Dur      time.Duration `env:"BAD_DUR"`
		}
		t.Setenv("BAD_BOOL", "maybe")
		t.Setenv("BAD_INT", "abc")
		t.Setenv("BAD_UINT", "-5")
		t.Setenv("BAD_FLOAT", "NaN")
		t.Setenv("BAD_DUR", "forever")

		_, err := config.Load[badTypes](context.Background())
		if !errors.Is(err, config.ErrInvalidValue) {
			t.Fatalf("error = %v, want ErrInvalidValue", err)
		}
	})

	t.Run("unsupported field types fail with ErrInvalidTarget", func(t *testing.T) {
		type unsupportedSlice struct {
			Nums []int `env:"NUMS" default:"1,2"`
		}
		_, err := config.Load[unsupportedSlice](context.Background())
		if !errors.Is(err, config.ErrInvalidTarget) {
			t.Fatalf("error = %v, want ErrInvalidTarget", err)
		}

		type unsupportedChan struct {
			Ch chan int `env:"CH" default:"x"`
		}
		_, chanErr := config.Load[unsupportedChan](context.Background())
		if !errors.Is(chanErr, config.ErrInvalidTarget) {
			t.Fatalf("error = %v, want ErrInvalidTarget", chanErr)
		}
	})
}

type embeddedSingleConfig struct {
	config.PostgresConfig
}

type customValidatedConfig struct {
	config.ServiceInfo
	MinWorkers int `env:"MIN_WORKERS" default:"1"`
}

func (c customValidatedConfig) Validate() error {
	if c.MinWorkers < 1 {
		return errors.New("min workers must be >= 1")
	}
	return nil
}

type customPtrValidatedConfig struct {
	config.ServiceInfo
	MaxRetries int `env:"MAX_RETRIES" default:"3"`
}

func (c *customPtrValidatedConfig) Validate() error {
	if c.MaxRetries < 0 {
		return errors.New("max retries must be >= 0")
	}
	return nil
}

func TestLoadPromotedAndCustomValidators(t *testing.T) {
	t.Run("single embedded struct does not duplicate validation errors", func(t *testing.T) {
		t.Setenv("ENVIRONMENT", "prod")
		t.Setenv("DB_SSLMODE", "disable")

		_, err := config.Load[embeddedSingleConfig](context.Background())
		if !errors.Is(err, config.ErrInsecureCloudConfig) {
			t.Fatalf("error = %v, want ErrInsecureCloudConfig", err)
		}
		if strings.Count(err.Error(), "DB_SSLMODE must be") != 1 {
			t.Fatalf("expected single validation message, got: %v", err)
		}
	})

	t.Run("custom value-receiver Validate runs alongside embedded ServiceInfo", func(t *testing.T) {
		t.Setenv("SERVICE_NAME", "sim-dna")
		t.Setenv("MIN_WORKERS", "0")

		_, err := config.Load[customValidatedConfig](context.Background())
		if err == nil || !strings.Contains(err.Error(), "min workers") {
			t.Fatalf("expected custom Validate error, got: %v", err)
		}
	})

	t.Run("custom pointer-receiver Validate runs alongside embedded ServiceInfo", func(t *testing.T) {
		t.Setenv("SERVICE_NAME", "sim-dna")
		t.Setenv("MAX_RETRIES", "-1")

		_, err := config.Load[customPtrValidatedConfig](context.Background())
		if err == nil || !strings.Contains(err.Error(), "max retries") {
			t.Fatalf("expected custom pointer Validate error, got: %v", err)
		}
	})
}
