// SPDX-License-Identifier: BSD-3-Clause

package config_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ladrost/princesspink/libs/config"
)

const (
	// 64-byte synthetic hex Root KEK matching deploy/local/init-secrets.sh.
	testValidHexKEK = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef" +
		"fedcba9876543210fedcba9876543210fedcba9876543210fedcba9876543210"

	// 48-byte synthetic hex HMAC-SHA-384 blind-index master key (ADR-0024).
	testValidHexBidxKey = "a1b2c3d4e5f60718293a4b5c6d7e8f901122334455667788" +
		"99aabbccddeeff00102030405060708090a0b0c0d0e0f1020"

	// 32-byte synthetic hex DEK keyring payload.
	testValidHexDEKKeyring = "102132435465768798a9bacbdcedfe0f1f2e3d4c5b6a798897a6b5c4d3e2f100"
)

func TestEncryptionConfigLoadPrefixRedactionAndTLSPolicy(t *testing.T) {
	dir := t.TempDir()
	kekPath := writeTempSecretFile(t, dir, "kek-user-admin", testValidHexKEK+"\n")
	dekPath := writeTempSecretFile(t, dir, "dek-keyring-user-admin", testValidHexDEKKeyring+"\n")
	bidxPath := writeTempSecretFile(t, dir, "bidx-user-admin", testValidHexBidxKey+"\n")

	type userAdminConfig struct {
		Service    config.ServiceInfo
		Encryption config.EncryptionConfig `envPrefix:"USER_ADMIN_"`
	}

	t.Setenv("SERVICE_NAME", "user-admin")
	t.Setenv("SERVICE_NAMESPACE", "user-admin")
	t.Setenv("ENVIRONMENT", "prod")
	t.Setenv("USER_ADMIN_KEK_FILE", kekPath)
	t.Setenv("USER_ADMIN_DEK_KEYRING_FILE", dekPath)
	t.Setenv("USER_ADMIN_BIDX_KEY_FILE", bidxPath)
	t.Setenv("USER_ADMIN_ENCRYPTION_AEAD_ALG", "xchacha20-poly1305")
	t.Setenv("USER_ADMIN_TLS_PQ_REQUIRED", "true")
	t.Setenv("USER_ADMIN_TLS_ALLOW_PURE_MLKEM1024", "true")

	cfg, err := config.Load[userAdminConfig](context.Background())
	if err != nil {
		t.Fatalf("Load[userAdminConfig]() unexpected error: %v", err)
	}

	if cfg.Encryption.KEKFile != kekPath || cfg.Encryption.KEK.Expose() != testValidHexKEK {
		t.Fatalf("KEKFile/KEK mismatch: path=%q empty=%v", cfg.Encryption.KEKFile, cfg.Encryption.KEK.IsEmpty())
	}
	if cfg.Encryption.DEKKeyringFile != dekPath || cfg.Encryption.DEKKeyring.Expose() != testValidHexDEKKeyring {
		t.Fatalf("DEKKeyringFile/DEKKeyring mismatch")
	}
	if cfg.Encryption.BlindIndexKeyFile != bidxPath || cfg.Encryption.BlindIndexKey.Expose() != testValidHexBidxKey {
		t.Fatalf("BlindIndexKeyFile/BlindIndexKey mismatch")
	}
	if cfg.Encryption.AEADAlgorithm != config.AEADAlgorithmXChaCha20Poly1305 {
		t.Fatalf("AEADAlgorithm = %q, want %q", cfg.Encryption.AEADAlgorithm, config.AEADAlgorithmXChaCha20Poly1305)
	}
	if !cfg.Encryption.TLSRequirePQ || !cfg.Encryption.TLSAllowPureMLKEM1024 {
		t.Fatalf("TLS policy flags = (%v, %v), want (true, true)", cfg.Encryption.TLSRequirePQ, cfg.Encryption.TLSAllowPureMLKEM1024)
	}

	// Verify config.Secret redaction across fmt, JSON, and structured slog logs.
	jsonBytes, err := json.Marshal(cfg.Encryption)
	if err != nil {
		t.Fatalf("json.Marshal(EncryptionConfig) error: %v", err)
	}
	var logBuf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logBuf, nil))
	logger.InfoContext(context.Background(), "encryption loaded", slog.Any("encryption", cfg.Encryption))

	formatted := fmt.Sprintf("%+v | %#v | %s | %s", cfg.Encryption, cfg.Encryption, string(jsonBytes), logBuf.String())
	for _, secret := range []string{testValidHexKEK, testValidHexDEKKeyring, testValidHexBidxKey} {
		if strings.Contains(formatted, secret) {
			t.Fatalf("EncryptionConfig leaked secret material in formatted output: %s", formatted)
		}
	}
	if !strings.Contains(string(jsonBytes), config.RedactedValue) || !strings.Contains(logBuf.String(), config.RedactedValue) {
		t.Fatalf("expected %q marker in JSON and slog output", config.RedactedValue)
	}

	// Verify ApplyTLSPolicy propagates TLSRequirePQ and TLSAllowPureMLKEM1024.
	applied := cfg.Encryption.ApplyTLSPolicy(config.TLSFileOptions{MTLSEnabled: true})
	if applied.RequirePQ == nil || !*applied.RequirePQ {
		t.Fatalf("ApplyTLSPolicy RequirePQ = %v, want *true", applied.RequirePQ)
	}
	if !applied.AllowPureMLKEM1024 {
		t.Fatal("ApplyTLSPolicy AllowPureMLKEM1024 = false, want true")
	}
}

func TestEncryptionConfigValidationFailures(t *testing.T) {
	dir := t.TempDir()
	validKEKFile := writeTempSecretFile(t, dir, "valid-kek", testValidHexKEK+"\n")
	weakHexKEKFile := writeTempSecretFile(t, dir, "weak-hex-kek", "0123456789abcdef0123456789abcdef\n") // 16 bytes < 32
	weakRawKEKFile := writeTempSecretFile(t, dir, "weak-raw-kek", "not-enough-entropy-key\n")
	zeroHexKEKFile := writeTempSecretFile(t, dir, "zero-hex-kek", strings.Repeat("00", 64)+"\n")
	weakBidxFile := writeTempSecretFile(t, dir, "weak-bidx", testValidHexDEKKeyring+"\n") // 32 bytes < 48
	weakDEKFile := writeTempSecretFile(t, dir, "weak-dek", "short-dek-value\n")
	sameAsKEKBidxFile := writeTempSecretFile(t, dir, "same-bidx", testValidHexKEK+"\n")

	cases := []struct {
		name      string
		env       config.Environment
		envVars   map[string]string
		wantErr   error
		noLeakStr string
	}{
		{
			name:    "missing KEK in local mode fails fast",
			env:     config.EnvironmentLocal,
			envVars: map[string]string{},
			wantErr: config.ErrMissingRequired,
		},
		{
			name:    "nonexistent KEK_FILE fails with ErrSecretFile",
			env:     config.EnvironmentLocal,
			envVars: map[string]string{"KEK_FILE": filepath.Join(dir, "missing-kek")},
			wantErr: config.ErrSecretFile,
		},
		{
			name:      "16-byte hex KEK below 32-byte minimum fails",
			env:       config.EnvironmentLocal,
			envVars:   map[string]string{"KEK_FILE": weakHexKEKFile},
			wantErr:   config.ErrInvalidValue,
			noLeakStr: "0123456789abcdef0123456789abcdef",
		},
		{
			name:      "short raw KEK fails",
			env:       config.EnvironmentLocal,
			envVars:   map[string]string{"KEK_FILE": weakRawKEKFile},
			wantErr:   config.ErrInvalidValue,
			noLeakStr: "not-enough-entropy-key",
		},
		{
			name:    "zero-entropy uniform KEK fails",
			env:     config.EnvironmentLocal,
			envVars: map[string]string{"KEK_FILE": zeroHexKEKFile},
			wantErr: config.ErrInvalidValue,
		},
		{
			name:    "invalid AEAD algorithm AES_128_GCM fails",
			env:     config.EnvironmentLocal,
			envVars: map[string]string{"KEK_FILE": validKEKFile, "ENCRYPTION_AEAD_ALG": "AES_128_GCM"},
			wantErr: config.ErrInvalidValue,
		},
		{
			name:      "weak DEK keyring below 32 bytes fails",
			env:       config.EnvironmentLocal,
			envVars:   map[string]string{"KEK_FILE": validKEKFile, "DEK_KEYRING_FILE": weakDEKFile},
			wantErr:   config.ErrInvalidValue,
			noLeakStr: "short-dek-value",
		},
		{
			name:      "32-byte blind index key below 48-byte HMAC-SHA-384 minimum fails",
			env:       config.EnvironmentLocal,
			envVars:   map[string]string{"KEK_FILE": validKEKFile, "BIDX_KEY_FILE": weakBidxFile},
			wantErr:   config.ErrInvalidValue,
			noLeakStr: testValidHexDEKKeyring,
		},
		{
			name:      "reusing KEK as blind index key fails",
			env:       config.EnvironmentLocal,
			envVars:   map[string]string{"KEK_FILE": validKEKFile, "BIDX_KEY_FILE": sameAsKEKBidxFile},
			wantErr:   config.ErrInvalidValue,
			noLeakStr: testValidHexKEK,
		},
		{
			name:      "inline KEK without KEK_FILE rejected in prod",
			env:       config.EnvironmentProd,
			envVars:   map[string]string{"KEK": testValidHexKEK},
			wantErr:   config.ErrInsecureCloudConfig,
			noLeakStr: testValidHexKEK,
		},
		{
			name:      "inline DEK_KEYRING without DEK_KEYRING_FILE rejected in staging",
			env:       config.EnvironmentStaging,
			envVars:   map[string]string{"KEK_FILE": validKEKFile, "DEK_KEYRING": testValidHexDEKKeyring},
			wantErr:   config.ErrInsecureCloudConfig,
			noLeakStr: testValidHexDEKKeyring,
		},
		{
			name:      "inline BIDX_KEY without BIDX_KEY_FILE rejected in dev",
			env:       config.EnvironmentDev,
			envVars:   map[string]string{"KEK_FILE": validKEKFile, "BIDX_KEY": testValidHexBidxKey},
			wantErr:   config.ErrInsecureCloudConfig,
			noLeakStr: testValidHexBidxKey,
		},
		{
			name:    "TLS_PQ_REQUIRED=false rejected in dev",
			env:     config.EnvironmentDev,
			envVars: map[string]string{"KEK_FILE": validKEKFile, "TLS_PQ_REQUIRED": "false"},
			wantErr: config.ErrInsecureCloudConfig,
		},
		{
			name:    "TLS_PQ_REQUIRED=false rejected in staging",
			env:     config.EnvironmentStaging,
			envVars: map[string]string{"KEK_FILE": validKEKFile, "TLS_PQ_REQUIRED": "false"},
			wantErr: config.ErrInsecureCloudConfig,
		},
		{
			name:    "TLS_PQ_REQUIRED=false rejected in prod",
			env:     config.EnvironmentProd,
			envVars: map[string]string{"KEK_FILE": validKEKFile, "TLS_PQ_REQUIRED": "false"},
			wantErr: config.ErrInsecureCloudConfig,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("ENVIRONMENT", tc.env.String())
			for k, v := range tc.envVars {
				t.Setenv(k, v)
			}

			_, err := config.Load[config.EncryptionConfig](context.Background())
			if err == nil {
				t.Fatalf("Load[EncryptionConfig]() = nil, want error wrapping %v", tc.wantErr)
			}
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("error = %v, want errors.Is(..., %v)", err, tc.wantErr)
			}
			if tc.noLeakStr != "" && strings.Contains(err.Error(), tc.noLeakStr) {
				t.Fatalf("validation error leaked secret material: %v", err)
			}
		})
	}
}

func TestEncryptionConfigLocalAllowsInlineKeyAndPQOptOut(t *testing.T) {
	t.Setenv("ENVIRONMENT", "local")
	t.Setenv("KEK", testValidHexKEK)
	t.Setenv("TLS_PQ_REQUIRED", "false")

	cfg, err := config.Load[config.EncryptionConfig](context.Background())
	if err != nil {
		t.Fatalf("local Load[EncryptionConfig]() unexpected error: %v", err)
	}
	if cfg.AEADAlgorithm != config.AEADAlgorithmAES256GCM {
		t.Fatalf("default AEADAlgorithm = %q, want %q", cfg.AEADAlgorithm, config.AEADAlgorithmAES256GCM)
	}
	if cfg.TLSRequirePQ {
		t.Fatal("TLSRequirePQ = true, want false in explicit local opt-out")
	}

	// Standalone ValidateCloudTLS catches missing KEKFile, weak files, and TLS_PQ_REQUIRED=false.
	if err := config.ValidateCloudTLS(cfg, config.EnvironmentProd); !errors.Is(err, config.ErrInsecureCloudConfig) {
		t.Fatalf("ValidateCloudTLS(prod) = %v, want ErrInsecureCloudConfig", err)
	}

	// Standalone Validate() reads KEKFile directly when KEK Secret was not populated via Load.
	dir := t.TempDir()
	kekPath := writeTempSecretFile(t, dir, "direct-kek", testValidHexKEK+"\n")
	direct := config.EncryptionConfig{
		KEKFile:       kekPath,
		AEADAlgorithm: config.AEADAlgorithmAES256GCM,
		TLSRequirePQ:  true,
	}
	if err := direct.Validate(); err != nil {
		t.Fatalf("direct.Validate() unexpected error: %v", err)
	}
	if err := config.ValidateCloudTLS(direct, config.EnvironmentProd); err != nil {
		t.Fatalf("ValidateCloudTLS(direct prod) unexpected error: %v", err)
	}

	// NUL byte path rejected.
	nulCfg := config.EncryptionConfig{
		KEKFile:       "/mnt/secrets/kek\x00bad",
		AEADAlgorithm: config.AEADAlgorithmAES256GCM,
		TLSRequirePQ:  true,
	}
	if err := nulCfg.Validate(); !errors.Is(err, config.ErrInvalidValue) {
		t.Fatalf("nulCfg.Validate() = %v, want ErrInvalidValue", err)
	}
}
