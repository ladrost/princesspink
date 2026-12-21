// SPDX-License-Identifier: BSD-3-Clause

package config_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	sharedcfg "github.com/ladrost/princesspink/libs/config"
	"github.com/ladrost/princesspink/libs/crypto"
	svccfg "github.com/ladrost/princesspink/services/user-admin/internal/config"
)

const testHexKEK = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef" +
	"fedcba9876543210fedcba9876543210fedcba9876543210fedcba9876543210"

// generateTestJWTKeyPEM mints an ephemeral FIPS 204 ML-DSA-65 private key PEM
// at test runtime so no hardcoded private key material is committed in source.
func generateTestJWTKeyPEM(t *testing.T) string {
	t.Helper()
	signer, err := crypto.GenerateMLDSASigner(crypto.SigAlgMLDSA65, "test-jwt-kid")
	if err != nil {
		t.Fatalf("GenerateMLDSASigner() unexpected error: %v", err)
	}
	pemBytes, err := signer.MarshalPEM()
	if err != nil {
		t.Fatalf("MLDSASigner.MarshalPEM() unexpected error: %v", err)
	}
	return strings.TrimSpace(string(pemBytes))
}

func writeTempSecret(t *testing.T, dir, name, content string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatalf("write temp secret %s: %v", name, err)
	}
	return p
}

func mapLookup(vals map[string]string) sharedcfg.Option {
	return sharedcfg.WithLookupEnv(func(key string) (string, bool) {
		v, ok := vals[key]
		return v, ok
	})
}

func baseLocalEnv(kekPath string) map[string]string {
	return map[string]string{
		"SERVICE_NAME":        "user-admin",
		"SERVICE_NAMESPACE":   "user-admin",
		"ENVIRONMENT":         "local",
		"DB_HOST":             "127.0.0.1",
		"DB_PORT":             "5432",
		"DB_NAME":             "princesspink",
		"DB_USER":             "user_admin_app",
		"DB_SSLMODE":          "disable",
		"USER_ADMIN_KEK_FILE": kekPath,
		"NATS_URL":            "nats://127.0.0.1:4222",
	}
}

func TestLoadLocalDefaultsAndGDPRSettings(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	kekPath := writeTempSecret(t, dir, "kek-user-admin", testHexKEK+"\n")
	jwtKey := generateTestJWTKeyPEM(t)
	jwtPath := writeTempSecret(t, dir, "jwt-mldsa-key", jwtKey+"\n")

	env := baseLocalEnv(kekPath)
	env["JWT_SIGNING_KEY_FILE"] = jwtPath
	env["MIN_USER_AGE_YEARS"] = "18"
	env["GDPR_ERASURE_GRACE_PERIOD"] = "24h"
	env["GDPR_EXPORT_TTL"] = "48h"
	env["GDPR_EXPORT_COOLDOWN"] = "12h"
	env["GDPR_SESSION_RETENTION_DAYS"] = "14"
	env["GDPR_AUDIT_RETENTION_DAYS"] = "365"
	env["GDPR_BAN_HOLD_RETENTION_DAYS"] = "180"

	cfg, err := svccfg.Load(context.Background(), mapLookup(env))
	if err != nil {
		t.Fatalf("Load() unexpected error: %v", err)
	}

	if cfg.Encryption.KEKFile != kekPath || cfg.Encryption.KEK.Expose() != testHexKEK {
		t.Fatalf("USER_ADMIN_KEK_FILE mismatch: path=%q empty=%v", cfg.Encryption.KEKFile, cfg.Encryption.KEK.IsEmpty())
	}
	if cfg.JWT.SigningKeyFile != jwtPath || cfg.JWT.SigningKey.Expose() != jwtKey {
		t.Fatalf("JWT_SIGNING_KEY_FILE mismatch: path=%q empty=%v", cfg.JWT.SigningKeyFile, cfg.JWT.SigningKey.IsEmpty())
	}
	if cfg.Argon2.MemoryKiB != svccfg.MinArgon2MemoryKiB || cfg.Argon2.Time != svccfg.MinArgon2Time || cfg.Argon2.Parallelism != svccfg.MinArgon2Parallelism {
		t.Fatalf("unexpected Argon2 defaults: %+v", cfg.Argon2)
	}
	if cfg.GDPR.MinUserAgeYears != 18 ||
		cfg.GDPR.ErasureGracePeriod != 24*time.Hour ||
		cfg.GDPR.ExportTTL != 48*time.Hour ||
		cfg.GDPR.ExportCooldown != 12*time.Hour ||
		cfg.GDPR.SessionRetentionDays != 14 ||
		cfg.GDPR.AuditRetentionDays != 365 ||
		cfg.GDPR.BanHoldRetentionDays != 180 {
		t.Fatalf("unexpected GDPR config values: %+v", cfg.GDPR)
	}

	// Verify secrets are redacted across fmt, JSON, and structured slog logs.
	jsonBytes, err := json.Marshal(cfg.JWT)
	if err != nil {
		t.Fatalf("json.Marshal(JWTConfig) error: %v", err)
	}
	var logBuf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logBuf, nil))
	logger.InfoContext(context.Background(), "jwt config loaded", slog.Any("jwt", cfg.JWT))

	keyLines := strings.Split(jwtKey, "\n")
	if len(keyLines) < 3 || keyLines[1] == "" {
		t.Fatalf("unexpected generated PEM format: %d lines", len(keyLines))
	}
	combined := fmt.Sprintf("%s %s %+v", string(jsonBytes), logBuf.String(), cfg.JWT)
	if strings.Contains(combined, keyLines[0]) || strings.Contains(combined, keyLines[1]) {
		t.Fatalf("JWTConfig leaked secret material: %s", combined)
	}
	if !strings.Contains(logBuf.String(), sharedcfg.RedactedValue) {
		t.Fatalf("expected %q in slog output, got %s", sharedcfg.RedactedValue, logBuf.String())
	}
}

func TestArgon2ValidationEnforcesOWASPMinimums(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	kekPath := writeTempSecret(t, dir, "kek-user-admin", testHexKEK+"\n")

	cases := []struct {
		name string
		key  string
		val  string
	}{
		{name: "low_memory", key: "ARGON2_MEMORY_KIB", val: "32768"},
		{name: "low_time", key: "ARGON2_TIME", val: "2"},
		{name: "low_parallelism", key: "ARGON2_PARALLELISM", val: "1"},
		{name: "low_salt", key: "ARGON2_SALT_LENGTH", val: "8"},
		{name: "low_key", key: "ARGON2_KEY_LENGTH", val: "16"},
		{name: "zero_concurrency", key: "ARGON2_MAX_CONCURRENT", val: "0"},
	}

	for _, tc := range cases {
		env := baseLocalEnv(kekPath)
		env[tc.key] = tc.val
		if _, err := svccfg.Load(context.Background(), mapLookup(env)); !errors.Is(err, sharedcfg.ErrInvalidValue) {
			t.Fatalf("case %s: expected ErrInvalidValue, got %v", tc.name, err)
		}
	}
}

func TestGDPRAndJWTValidationBounds(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	kekPath := writeTempSecret(t, dir, "kek-user-admin", testHexKEK+"\n")

	cases := []struct {
		name string
		key  string
		val  string
	}{
		{name: "age_too_low", key: "MIN_USER_AGE_YEARS", val: "12"},
		{name: "age_too_high", key: "MIN_USER_AGE_YEARS", val: "25"},
		{name: "grace_over_statutory", key: "GDPR_ERASURE_GRACE_PERIOD", val: "720h"},
		{name: "export_ttl_zero", key: "GDPR_EXPORT_TTL", val: "0s"},
		{name: "export_ttl_excessive", key: "GDPR_EXPORT_TTL", val: "200h"},
		{name: "negative_cooldown", key: "GDPR_EXPORT_COOLDOWN", val: "-1h"},
		{name: "session_retention_zero", key: "GDPR_SESSION_RETENTION_DAYS", val: "0"},
		{name: "audit_retention_too_short", key: "GDPR_AUDIT_RETENTION_DAYS", val: "7"},
		{name: "ban_hold_too_long", key: "GDPR_BAN_HOLD_RETENTION_DAYS", val: "2000"},
		{name: "jwt_alg_invalid", key: "JWT_SIGNING_ALG", val: "RS256"},
		{name: "jwt_access_ttl_too_long", key: "JWT_ACCESS_TOKEN_TTL", val: "30m"},
		{name: "jwt_refresh_below_access", key: "JWT_REFRESH_TOKEN_TTL", val: "10m"},
		{name: "mfa_step_up_too_long", key: "AUTH_MFA_STEP_UP_MAX_AGE", val: "10m"},
		{name: "outbox_batch_zero", key: "OUTBOX_BATCH_SIZE", val: "0"},
	}

	for _, tc := range cases {
		env := baseLocalEnv(kekPath)
		env[tc.key] = tc.val
		if _, err := svccfg.Load(context.Background(), mapLookup(env)); !errors.Is(err, sharedcfg.ErrInvalidValue) {
			t.Fatalf("case %s: expected ErrInvalidValue, got %v", tc.name, err)
		}
	}
}

func TestCloudSecurityGuardrailsAndMigrateSubset(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	kekPath := writeTempSecret(t, dir, "kek-user-admin", testHexKEK+"\n")
	certPath := writeTempSecret(t, dir, "cert.pem", "dummy-cert")
	keyPath := writeTempSecret(t, dir, "key.pem", "dummy-key")
	caPath := writeTempSecret(t, dir, "ca.pem", "dummy-ca")
	jwtPath := writeTempSecret(t, dir, "jwt.pem", generateTestJWTKeyPEM(t)+"\n")

	// LoadMigrate succeeds in prod with ONLY PostgreSQL verify-full + USER_ADMIN_KEK_FILE
	// without requiring JWT, NATS, or gRPC server certificates (ADR-0017).
	migrateProdEnv := map[string]string{
		"SERVICE_NAME":        "user-admin",
		"SERVICE_NAMESPACE":   "user-admin",
		"ENVIRONMENT":         "prod",
		"DB_HOST":             "pg.private.postgres.database.azure.com",
		"DB_PORT":             "5432",
		"DB_NAME":             "princesspink",
		"DB_USER":             "user_admin_migrator",
		"DB_SSLMODE":          "verify-full",
		"DB_SSLROOTCERT":      caPath,
		"USER_ADMIN_KEK_FILE": kekPath,
		"LOG_FORMAT":          "json",
	}
	mCfg, err := svccfg.LoadMigrate(context.Background(), mapLookup(migrateProdEnv))
	if err != nil {
		t.Fatalf("LoadMigrate(prod) unexpected error: %v", err)
	}
	if mCfg.Service.Environment != sharedcfg.EnvironmentProd {
		t.Fatalf("Environment = %q, want prod", mCfg.Service.Environment)
	}

	// Full serve config in prod must fail fast when JWT_SIGNING_KEY_FILE or MFA flags are missing.
	serveProdEnv := map[string]string{
		"SERVICE_NAME":                       "user-admin",
		"SERVICE_NAMESPACE":                  "user-admin",
		"ENVIRONMENT":                        "prod",
		"SERVER_TLS_ENABLED":                 "true",
		"SERVER_MTLS_ENABLED":                "true",
		"SERVER_TLS_MIN_VERSION":             "1.3",
		"SERVER_TLS_CERT_FILE":               certPath,
		"SERVER_TLS_KEY_FILE":                keyPath,
		"SERVER_TLS_CA_FILE":                 caPath,
		"DB_HOST":                            "pg.private.postgres.database.azure.com",
		"DB_NAME":                            "princesspink",
		"DB_USER":                            "user_admin_app",
		"DB_SSLMODE":                         "verify-full",
		"DB_SSLROOTCERT":                     caPath,
		"USER_ADMIN_KEK_FILE":                kekPath,
		"NATS_URL":                           "tls://nats.messaging.svc:4222",
		"NATS_TLS_ENABLED":                   "true",
		"NATS_MTLS_ENABLED":                  "true",
		"NATS_TLS_MIN_VERSION":               "1.3",
		"NATS_TLS_CERT_FILE":                 certPath,
		"NATS_TLS_KEY_FILE":                  keyPath,
		"NATS_TLS_CA_FILE":                   caPath,
		"OTEL_EXPORTER_OTLP_ENDPOINT":        "https://otel.observability.svc:4317",
		"OTEL_EXPORTER_OTLP_TLS_ENABLED":     "true",
		"OTEL_EXPORTER_OTLP_MTLS_ENABLED":    "true",
		"OTEL_EXPORTER_OTLP_TLS_MIN_VERSION": "1.3",
		"OTEL_EXPORTER_OTLP_TLS_CERT_FILE":   certPath,
		"OTEL_EXPORTER_OTLP_TLS_KEY_FILE":    keyPath,
		"OTEL_EXPORTER_OTLP_TLS_CA_FILE":     caPath,
		"TELEMETRY_METRICS_TLS_ENABLED":      "true",
		"REQUIRE_ADMIN_MFA":                  "true",
		"REQUIRE_GM_MFA":                     "true",
		"REQUIRE_SCIENTIST_MFA":              "true",
		"REQUIRE_EMAIL_VERIFICATION":         "true",
		"JWT_SIGNING_KEY_FILE":               jwtPath,
		"CHARACTER_REGISTRY_GRPC_TARGET":     "character-registry.character-sheet.svc:50051",
		"CHAT_SERVICE_GRPC_TARGET":           "chat-service.chat.svc:50051",
		"WEBSITE_SERVICE_GRPC_TARGET":        "website-service.website.svc:50051",
	}

	if _, err := svccfg.Load(context.Background(), mapLookup(serveProdEnv)); err != nil {
		t.Fatalf("Load(prod complete) unexpected error: %v", err)
	}

	delete(serveProdEnv, "JWT_SIGNING_KEY_FILE")
	if _, err := svccfg.Load(context.Background(), mapLookup(serveProdEnv)); !errors.Is(err, sharedcfg.ErrInsecureCloudConfig) {
		t.Fatalf("expected ErrInsecureCloudConfig when JWT_SIGNING_KEY_FILE missing in prod, got %v", err)
	}

	serveProdEnv["JWT_SIGNING_KEY_FILE"] = jwtPath
	serveProdEnv["REQUIRE_ADMIN_MFA"] = "false"
	if _, err := svccfg.Load(context.Background(), mapLookup(serveProdEnv)); !errors.Is(err, sharedcfg.ErrInsecureCloudConfig) {
		t.Fatalf("expected ErrInsecureCloudConfig when REQUIRE_ADMIN_MFA=false in prod, got %v", err)
	}

	serveProdEnv["REQUIRE_ADMIN_MFA"] = "true"
	serveProdEnv["REQUIRE_SCIENTIST_MFA"] = "false"
	if _, err := svccfg.Load(context.Background(), mapLookup(serveProdEnv)); !errors.Is(err, sharedcfg.ErrInsecureCloudConfig) {
		t.Fatalf("expected ErrInsecureCloudConfig when REQUIRE_SCIENTIST_MFA=false in prod, got %v", err)
	}

	serveProdEnv["REQUIRE_SCIENTIST_MFA"] = "true"
	for _, targetEnv := range []string{"CHARACTER_REGISTRY_GRPC_TARGET", "CHAT_SERVICE_GRPC_TARGET", "WEBSITE_SERVICE_GRPC_TARGET"} {
		bad := copyEnv(serveProdEnv)
		delete(bad, targetEnv)
		if _, err := svccfg.Load(context.Background(), mapLookup(bad)); !errors.Is(err, sharedcfg.ErrMissingRequired) {
			t.Fatalf("expected ErrMissingRequired when %s missing in prod, got %v", targetEnv, err)
		}
	}

	for _, badTLS := range []struct {
		key string
		val string
	}{
		{key: "GRPC_CLIENT_TLS_ENABLED", val: "false"},
		{key: "GRPC_CLIENT_MTLS_ENABLED", val: "false"},
		{key: "GRPC_CLIENT_TLS_MIN_VERSION", val: "1.2"},
	} {
		bad := copyEnv(serveProdEnv)
		bad[badTLS.key] = badTLS.val
		if _, err := svccfg.Load(context.Background(), mapLookup(bad)); !errors.Is(err, sharedcfg.ErrInsecureCloudConfig) {
			t.Fatalf("expected ErrInsecureCloudConfig for %s=%s in prod, got %v", badTLS.key, badTLS.val, err)
		}
	}

	// Verify local UpstreamClientsConfig bounds (timeouts, NUL bytes, unpaired TLS files).
	for _, badLocal := range []struct {
		key string
		val string
	}{
		{key: "CHARACTER_REGISTRY_CALL_TIMEOUT", val: "0s"},
		{key: "CHARACTER_REGISTRY_CALL_TIMEOUT", val: "61s"},
		{key: "GDPR_EXPORT_COLLECTOR_CALL_TIMEOUT", val: "0s"},
		{key: "GDPR_EXPORT_COLLECTOR_CALL_TIMEOUT", val: "61s"},
		{key: "CHARACTER_REGISTRY_GRPC_TARGET", val: "bad\x00host:50051"},
		{key: "GRPC_CLIENT_TLS_CERT_FILE", val: certPath},
	} {
		bad := baseLocalEnv(kekPath)
		bad[badLocal.key] = badLocal.val
		if _, err := svccfg.Load(context.Background(), mapLookup(bad)); !errors.Is(err, sharedcfg.ErrInvalidValue) {
			t.Fatalf("expected ErrInvalidValue for %s=%q in local, got %v", badLocal.key, badLocal.val, err)
		}
	}
}

func TestBootstrapAndBreakGlassConfigLoaders(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	kekPath := writeTempSecret(t, dir, "kek-user-admin", testHexKEK+"\n")
	caPath := writeTempSecret(t, dir, "ca.pem", "dummy-ca")
	emailPath := writeTempSecret(t, dir, "bootstrap-email", "ops-admin@princesspink.example\n")
	pwPath := writeTempSecret(t, dir, "bootstrap-password", "HighEntropyCloudBootstrap!2026\n")
	shortPwPath := writeTempSecret(t, dir, "bootstrap-short-pw", "ShortPass1234!\n")

	prodBootstrapEnv := map[string]string{
		"SERVICE_NAME":                      "user-admin",
		"SERVICE_NAMESPACE":                 "user-admin",
		"ENVIRONMENT":                       "prod",
		"DB_HOST":                           "pg.private.postgres.database.azure.com",
		"DB_PORT":                           "5432",
		"DB_NAME":                           "princesspink",
		"DB_USER":                           "user_admin_app",
		"DB_SSLMODE":                        "verify-full",
		"DB_SSLROOTCERT":                    caPath,
		"USER_ADMIN_KEK_FILE":               kekPath,
		"LOG_FORMAT":                        "json",
		"BOOTSTRAP_ADMIN_EMAIL_FILE":        emailPath,
		"BOOTSTRAP_ADMIN_PASSWORD_FILE":     pwPath,
		"BOOTSTRAP_ADMIN_DISPLAY_NAME":      "Platform Custodian",
		"BOOTSTRAP_FORCE_PASSWORD_ROTATION": "true",
	}

	bCfg, err := svccfg.LoadBootstrap(context.Background(), mapLookup(prodBootstrapEnv))
	if err != nil {
		t.Fatalf("LoadBootstrap(prod) unexpected error: %v", err)
	}
	if bCfg.Bootstrap.Email.Expose() != "ops-admin@princesspink.example" {
		t.Fatalf("Bootstrap.Email = %q", bCfg.Bootstrap.Email.Expose())
	}
	if bCfg.Bootstrap.Password.Expose() != "HighEntropyCloudBootstrap!2026" {
		t.Fatalf("Bootstrap.Password mismatch")
	}
	if !bCfg.Bootstrap.ForcePasswordRotationEnabled() {
		t.Fatal("ForcePasswordRotationEnabled must be true")
	}
	if strings.Contains(bCfg.Bootstrap.Email.String(), "ops-admin") || strings.Contains(bCfg.Bootstrap.Password.String(), "HighEntropy") {
		t.Fatal("bootstrap secrets leaked in String()")
	}

	// Cloud bootstrap rejects < 20-char password.
	badShort := copyEnv(prodBootstrapEnv)
	badShort["BOOTSTRAP_ADMIN_PASSWORD_FILE"] = shortPwPath
	if _, shortErr := svccfg.LoadBootstrap(context.Background(), mapLookup(badShort)); !errors.Is(shortErr, sharedcfg.ErrInvalidValue) {
		t.Fatalf("short cloud bootstrap password err = %v, want ErrInvalidValue", shortErr)
	}

	// Cloud bootstrap rejects force_password_rotation=false.
	badNoRotate := copyEnv(prodBootstrapEnv)
	badNoRotate["BOOTSTRAP_FORCE_PASSWORD_ROTATION"] = "false"
	if _, rotErr := svccfg.LoadBootstrap(context.Background(), mapLookup(badNoRotate)); !errors.Is(rotErr, sharedcfg.ErrInsecureCloudConfig) {
		t.Fatalf("force_password_rotation=false in prod err = %v, want ErrInsecureCloudConfig", rotErr)
	}

	// Cloud bootstrap rejects plaintext BOOTSTRAP_ADMIN_PASSWORD without *_FILE.
	badPlaintext := copyEnv(prodBootstrapEnv)
	delete(badPlaintext, "BOOTSTRAP_ADMIN_PASSWORD_FILE")
	badPlaintext["BOOTSTRAP_ADMIN_PASSWORD"] = "HighEntropyCloudBootstrap!2026"
	if _, ptErr := svccfg.LoadBootstrap(context.Background(), mapLookup(badPlaintext)); !errors.Is(ptErr, sharedcfg.ErrInsecureCloudConfig) {
		t.Fatalf("plaintext cloud bootstrap password err = %v, want ErrInsecureCloudConfig", ptErr)
	}

	// Minimal break-glass admin-recover-mfa config loads strictly with DB + KEK in prod.
	recoverEnv := map[string]string{
		"SERVICE_NAME":        "user-admin",
		"SERVICE_NAMESPACE":   "user-admin",
		"ENVIRONMENT":         "prod",
		"DB_HOST":             "pg.private.postgres.database.azure.com",
		"DB_NAME":             "princesspink",
		"DB_USER":             "user_admin_app",
		"DB_SSLMODE":          "verify-full",
		"DB_SSLROOTCERT":      caPath,
		"USER_ADMIN_KEK_FILE": kekPath,
		"LOG_FORMAT":          "json",
	}
	rCfg, err := svccfg.LoadAdminRecoverMFA(context.Background(), mapLookup(recoverEnv))
	if err != nil {
		t.Fatalf("LoadAdminRecoverMFA(prod) unexpected error: %v", err)
	}
	if rCfg.SessionPresenceTTL != svccfg.DefaultBreakGlassPresenceTTL {
		t.Fatalf("SessionPresenceTTL = %s, want %s", rCfg.SessionPresenceTTL, svccfg.DefaultBreakGlassPresenceTTL)
	}
	recoverEnv["AUTH_BREAK_GLASS_PRESENCE_TTL"] = "0s"
	if _, ttlErr := svccfg.LoadAdminRecoverMFA(context.Background(), mapLookup(recoverEnv)); !errors.Is(ttlErr, sharedcfg.ErrInvalidValue) {
		t.Fatalf("zero break-glass presence TTL err = %v, want ErrInvalidValue", ttlErr)
	}

	// Cover LoadMigrate, LoadGDPRSweep, GDPRConfig boundaries, and LogValue redaction.
	migCfg, err := svccfg.LoadMigrate(context.Background(), mapLookup(recoverEnv))
	if err != nil || migCfg.Service.Name != "user-admin" {
		t.Fatalf("LoadMigrate(prod) = (%+v, %v)", migCfg, err)
	}
	sweepEnv := copyEnv(recoverEnv)
	sweepEnv["REQUIRE_GM_MFA"] = "true"
	sweepEnv["REQUIRE_SCIENTIST_MFA"] = "true"
	sweepEnv["REQUIRE_EMAIL_VERIFICATION"] = "true"
	sweepEnv["WEBAUTHN_REQUIRE_UV"] = "true"
	sweepEnv["WEBAUTHN_RP_ID"] = "princesspink.example"
	sweepEnv["WEBAUTHN_ORIGINS"] = "https://princesspink.example"
	sweepEnv["GDPR_SWEEP_BATCH_SIZE"] = "50"
	sweepCfg, err := svccfg.LoadGDPRSweep(context.Background(), mapLookup(sweepEnv))
	if err != nil || sweepCfg.GDPR.SweepBatchSize != 50 {
		t.Fatalf("LoadGDPRSweep(prod) = (%+v, %v)", sweepCfg, err)
	}
	sweepEnv["MIN_USER_AGE_YEARS"] = "12"
	if _, ageErr := svccfg.LoadGDPRSweep(context.Background(), mapLookup(sweepEnv)); !errors.Is(ageErr, sharedcfg.ErrInvalidValue) {
		t.Fatalf("age < 13 err = %v, want ErrInvalidValue", ageErr)
	}
	sweepEnv["MIN_USER_AGE_YEARS"] = "16"
	sweepEnv["GDPR_ERASURE_GRACE_PERIOD"] = "720h"
	if _, graceErr := svccfg.LoadGDPRSweep(context.Background(), mapLookup(sweepEnv)); !errors.Is(graceErr, sharedcfg.ErrInvalidValue) {
		t.Fatalf("grace >= 29d err = %v, want ErrInvalidValue", graceErr)
	}
	sweepEnv["GDPR_ERASURE_GRACE_PERIOD"] = "168h"
	sweepEnv["GDPR_BAN_HOLD_RETENTION_DAYS"] = "2000"
	if _, banErr := svccfg.LoadGDPRSweep(context.Background(), mapLookup(sweepEnv)); !errors.Is(banErr, sharedcfg.ErrInvalidValue) {
		t.Fatalf("ban hold > 1095d err = %v, want ErrInvalidValue", banErr)
	}
	logVal := bCfg.Bootstrap.LogValue().String()
	if strings.Contains(logVal, "ops-admin") || strings.Contains(logVal, "HighEntropy") {
		t.Fatalf("BootstrapAdminConfig.LogValue leaked secret: %q", logVal)
	}
}

func copyEnv(src map[string]string) map[string]string {
	dst := make(map[string]string, len(src))
	maps.Copy(dst, src)
	return dst
}
