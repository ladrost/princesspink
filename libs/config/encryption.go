// SPDX-License-Identifier: BSD-3-Clause

package config

import (
	"context"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"strings"
)

const (
	// MinEncryptionKeyBytes is the minimum effective key material length in
	// bytes (32 bytes / 256 bits) required for per-bounded-context Root KEK
	// seeds and DEK keyring files (matching libs/crypto MinKEKSeedSize and
	// DEKSize; ADR-0024).
	MinEncryptionKeyBytes = 32

	// MinBlindIndexKeyBytes is the minimum effective key material length in
	// bytes (48 bytes / 384 bits) required for HMAC-SHA-384 blind-index master
	// keys and de-identification peppers (matching libs/crypto
	// BlindIndexKeySize; ADR-0024).
	MinBlindIndexKeyBytes = 48
)

// AEADAlgorithm identifies the quantum-safe symmetric AEAD cipher configured
// for ppenc1 column-/field-level encryption (ADR-0024).
type AEADAlgorithm string

const (
	// AEADAlgorithmAES256GCM selects NIST SP 800-38D AES-256-GCM (256-bit key,
	// 96-bit random nonce, 128-bit authentication tag). Default algorithm for
	// hardware AES-NI / ARMv8-CE acceleration.
	AEADAlgorithmAES256GCM AEADAlgorithm = "AES_256_GCM"

	// AEADAlgorithmXChaCha20Poly1305 selects XChaCha20-Poly1305 (256-bit key,
	// 192-bit random nonce, 128-bit authentication tag) for high-volume
	// stateless encryption.
	AEADAlgorithmXChaCha20Poly1305 AEADAlgorithm = "XCHACHA20_POLY1305"
)

// IsValid reports whether a is a PrincessPink-permitted [AEADAlgorithm].
func (a AEADAlgorithm) IsValid() bool {
	return a == AEADAlgorithmAES256GCM || a == AEADAlgorithmXChaCha20Poly1305
}

// String returns the canonical SQL/schema AEAD algorithm identifier
// ("AES_256_GCM" or "XCHACHA20_POLY1305").
func (a AEADAlgorithm) String() string {
	return string(a)
}

// UnmarshalText parses and normalizes an [AEADAlgorithm] case-insensitively,
// accepting hyphenated aliases ("aes-256-gcm" and "xchacha20-poly1305") to
// match libs/crypto.ParseAlgorithm.
func (a *AEADAlgorithm) UnmarshalText(text []byte) error {
	normalized := AEADAlgorithm(strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(string(text)), "-", "_")))
	if !normalized.IsValid() {
		return fmt.Errorf("%w: ENCRYPTION_AEAD_ALG %q must be one of AES_256_GCM, XCHACHA20_POLY1305", ErrInvalidValue, string(text))
	}
	*a = normalized
	return nil
}

// EncryptionConfig configures per-bounded-context quantum-safe encryption key
// mounts, symmetric AEAD cipher selection, and Post-Quantum Hybrid TLS 1.3
// enforcement for stateful PrincessPink microservices (ADR-0006, ADR-0024).
//
// Microservices that persist Tier 1–3 encrypted PostgreSQL 19+ columns/fields
// or encrypted SQLite gamete artifacts embed EncryptionConfig—optionally scoped
// per bounded context via envPrefix (for example envPrefix:"USER_ADMIN_" maps
// KEKFile to USER_ADMIN_KEK_FILE). Stateless services (such as frontend-*,
// attr-*, portrait-renderer, and eco-orchestrator) do not embed
// EncryptionConfig so they hold zero persistence encryption keys (ADR-0024 §3.1).
//
// Sensitive key material loaded into [EncryptionConfig.KEK],
// [EncryptionConfig.DEKKeyring], and [EncryptionConfig.BlindIndexKey] is
// wrapped in [Secret] so fmt, JSON, text, and log/slog formatting always emit
// [RedactedValue] ("[REDACTED]").
type EncryptionConfig struct {
	// KEKFile is the path to the mounted per-bounded-context Root KEK file
	// (Azure Key Vault Secrets Store CSI volume in AKS or untracked
	// .local/secrets/kek-* locally). Mandatory in cloud environments.
	KEKFile string `env:"KEK_FILE"`

	// KEK holds the trimmed Root KEK material automatically loaded from
	// KEK_FILE via *_FILE indirection (or KEK strictly in local tests) and
	// unconditionally redacted in logs, JSON, and fmt output.
	KEK Secret `env:"KEK"`

	// DEKKeyringFile optionally points to a mounted per-context DEK keyring
	// file for bootstrap or offline artifact unwrapping.
	DEKKeyringFile string `env:"DEK_KEYRING_FILE"`

	// DEKKeyring holds optional trimmed DEK keyring material loaded from
	// DEK_KEYRING_FILE via *_FILE indirection and unconditionally redacted.
	DEKKeyring Secret `env:"DEK_KEYRING"`

	// BlindIndexKeyFile optionally points to a mounted per-context
	// HMAC-SHA-384 blind-index master key or stats pepper file (>= 48 bytes).
	BlindIndexKeyFile string `env:"BIDX_KEY_FILE"`

	// BlindIndexKey holds optional trimmed blind-index key material loaded
	// from BIDX_KEY_FILE via *_FILE indirection and unconditionally redacted.
	BlindIndexKey Secret `env:"BIDX_KEY"`

	// AEADAlgorithm selects the ppenc1 symmetric AEAD cipher ("AES_256_GCM" or
	// "XCHACHA20_POLY1305"; default "AES_256_GCM").
	AEADAlgorithm AEADAlgorithm `env:"ENCRYPTION_AEAD_ALG" default:"AES_256_GCM"`

	// TLSRequirePQ enforces Post-Quantum Hybrid TLS 1.3 key exchange
	// (SecP384r1MLKEM1024, X25519MLKEM768, SecP256r1MLKEM768, and optional
	// pure MLKEM1024). Mandatory true in dev, staging, and prod (ADR-0024).
	TLSRequirePQ bool `env:"TLS_PQ_REQUIRED" default:"true"`

	// TLSAllowPureMLKEM1024 optionally enables pure FIPS 203 tls.MLKEM1024
	// alongside hybrid post-quantum key exchanges for internal AKS mTLS links.
	TLSAllowPureMLKEM1024 bool `env:"TLS_ALLOW_PURE_MLKEM1024" default:"false"`
}

// ApplyTLSPolicy returns a copy of opts updated with [EncryptionConfig.TLSRequirePQ]
// and [EncryptionConfig.TLSAllowPureMLKEM1024] for direct consumption by
// [BuildServerTLSConfig] and [BuildClientTLSConfig].
func (c EncryptionConfig) ApplyTLSPolicy(opts TLSFileOptions) TLSFileOptions {
	reqPQ := c.TLSRequirePQ
	opts.RequirePQ = &reqPQ
	if c.TLSAllowPureMLKEM1024 {
		opts.AllowPureMLKEM1024 = true
	}
	return opts
}

// LogValue implements [slog.LogValuer] and emits only non-secret encryption
// policy metadata and file paths while unconditionally redacting all loaded
// key material.
func (c EncryptionConfig) LogValue() slog.Value {
	return slog.GroupValue(
		slog.String("aead_algorithm", c.AEADAlgorithm.String()),
		slog.Bool("tls_require_pq", c.TLSRequirePQ),
		slog.Bool("tls_allow_pure_mlkem1024", c.TLSAllowPureMLKEM1024),
		slog.String("kek_file", c.KEKFile),
		slog.Any("kek", c.KEK),
		slog.String("dek_keyring_file", c.DEKKeyringFile),
		slog.Any("dek_keyring", c.DEKKeyring),
		slog.String("bidx_key_file", c.BlindIndexKeyFile),
		slog.Any("bidx_key", c.BlindIndexKey),
	)
}

// Validate enforces fail-fast per-bounded-context encryption startup invariants
// across all environments (local, dev, staging, and prod): valid AEAD cipher,
// safe file paths, mandatory non-empty Root KEK meeting the 256-bit minimum,
// valid optional DEK keyring and 384-bit blind-index key material, and
// prohibition against reusing the Root KEK as the blind-index master key
// (ADR-0006, ADR-0024). Validation errors never echo raw key material.
func (c EncryptionConfig) Validate() error {
	var errs []error
	for name, pathVal := range map[string]string{
		"KEK_FILE":         c.KEKFile,
		"DEK_KEYRING_FILE": c.DEKKeyringFile,
		"BIDX_KEY_FILE":    c.BlindIndexKeyFile,
	} {
		if strings.ContainsRune(pathVal, 0) {
			errs = append(errs, fmt.Errorf("%w: %s must not contain NUL bytes", ErrInvalidValue, name))
		}
	}

	if !c.AEADAlgorithm.IsValid() {
		errs = append(errs, fmt.Errorf("%w: ENCRYPTION_AEAD_ALG %q must be one of AES_256_GCM, XCHACHA20_POLY1305", ErrInvalidValue, string(c.AEADAlgorithm)))
	}

	kekRaw, kekErr := resolveAndValidateKey("KEK_FILE", "KEK", c.KEKFile, c.KEK, true, MinEncryptionKeyBytes)
	if kekErr != nil {
		errs = append(errs, kekErr)
	}

	if _, dekErr := resolveAndValidateKey("DEK_KEYRING_FILE", "DEK_KEYRING", c.DEKKeyringFile, c.DEKKeyring, false, MinEncryptionKeyBytes); dekErr != nil {
		errs = append(errs, dekErr)
	}

	bidxRaw, bidxErr := resolveAndValidateKey("BIDX_KEY_FILE", "BIDX_KEY", c.BlindIndexKeyFile, c.BlindIndexKey, false, MinBlindIndexKeyBytes)
	if bidxErr != nil {
		errs = append(errs, bidxErr)
	}

	// ADR-0024 §3.1 & libs/crypto mandate strictly independent Root KEK and
	// HMAC-SHA-384 blind-index key material.
	if kekRaw != "" && bidxRaw != "" && subtle.ConstantTimeCompare([]byte(kekRaw), []byte(bidxRaw)) == 1 {
		errs = append(errs, fmt.Errorf("%w: BIDX_KEY must be cryptographically independent from KEK (ADR-0024)", ErrInvalidValue))
	}

	return errors.Join(errs...)
}

// ValidateForEnvironment enforces ADR-0024 cloud encryption guardrails in dev,
// staging, and prod: mandatory TLS_PQ_REQUIRED=true, mandatory file-mounted
// per-context Root KEK (KEK_FILE via Azure Key Vault CSI, never bare plaintext
// environment variables), valid AEAD algorithm, and file-mounted optional DEK
// keyring and blind-index keys.
func (c EncryptionConfig) ValidateForEnvironment(env Environment) error {
	if !env.IsCloud() {
		return nil
	}

	var errs []error
	if !c.TLSRequirePQ {
		errs = append(errs, fmt.Errorf("%w: TLS_PQ_REQUIRED must be true in cloud environment %q (ADR-0024)", ErrInsecureCloudConfig, env))
	}
	if !c.AEADAlgorithm.IsValid() {
		errs = append(errs, fmt.Errorf("%w: ENCRYPTION_AEAD_ALG %q must be one of AES_256_GCM, XCHACHA20_POLY1305 in cloud environment %q", ErrInvalidValue, string(c.AEADAlgorithm), env))
	}
	var kekRaw, bidxRaw string
	if strings.TrimSpace(c.KEKFile) == "" {
		errs = append(errs, fmt.Errorf("%w: KEK_FILE must mount a per-context Key Vault CSI Root KEK file in cloud environment %q (ADR-0024)", ErrInsecureCloudConfig, env))
	} else {
		var err error
		kekRaw, err = resolveAndValidateKey("KEK_FILE", "KEK", c.KEKFile, c.KEK, true, MinEncryptionKeyBytes)
		if err != nil {
			errs = append(errs, err)
		}
	}

	if !c.DEKKeyring.IsEmpty() && strings.TrimSpace(c.DEKKeyringFile) == "" {
		errs = append(errs, fmt.Errorf("%w: DEK_KEYRING must be mounted via DEK_KEYRING_FILE in cloud environment %q (ADR-0006, ADR-0024)", ErrInsecureCloudConfig, env))
	} else if strings.TrimSpace(c.DEKKeyringFile) != "" {
		if _, err := resolveAndValidateKey("DEK_KEYRING_FILE", "DEK_KEYRING", c.DEKKeyringFile, c.DEKKeyring, false, MinEncryptionKeyBytes); err != nil {
			errs = append(errs, err)
		}
	}

	if !c.BlindIndexKey.IsEmpty() && strings.TrimSpace(c.BlindIndexKeyFile) == "" {
		errs = append(errs, fmt.Errorf("%w: BIDX_KEY must be mounted via BIDX_KEY_FILE in cloud environment %q (ADR-0006, ADR-0024)", ErrInsecureCloudConfig, env))
	} else if strings.TrimSpace(c.BlindIndexKeyFile) != "" {
		var err error
		bidxRaw, err = resolveAndValidateKey("BIDX_KEY_FILE", "BIDX_KEY", c.BlindIndexKeyFile, c.BlindIndexKey, false, MinBlindIndexKeyBytes)
		if err != nil {
			errs = append(errs, err)
		}
	}

	if kekRaw != "" && bidxRaw != "" && subtle.ConstantTimeCompare([]byte(kekRaw), []byte(bidxRaw)) == 1 {
		errs = append(errs, fmt.Errorf("%w: BIDX_KEY must be cryptographically independent from KEK in cloud environment %q (ADR-0024)", ErrInvalidValue, env))
	}

	return errors.Join(errs...)
}

func resolveAndValidateKey(fileEnv, keyEnv, filePath string, secretVal Secret, required bool, minBytes int) (string, error) {
	trimmedPath := strings.TrimSpace(filePath)
	raw := strings.TrimSpace(secretVal.Expose())

	if raw == "" && trimmedPath != "" {
		content, err := readSecretFile(context.Background(), fileEnv, trimmedPath, DefaultMaxSecretFileBytes)
		if err != nil {
			return "", err
		}
		raw = content
	}

	if raw == "" {
		if required {
			return "", fmt.Errorf("%w: %s (or %s) is required for per-context encryption (ADR-0024)", ErrMissingRequired, fileEnv, keyEnv)
		}
		return "", nil
	}

	if err := validateKeyMaterial(keyEnv, raw, minBytes); err != nil {
		return "", err
	}
	return raw, nil
}

func validateKeyMaterial(name, raw string, minBytes int) error {
	effective := []byte(raw)
	if isEvenASCIIHex(raw) {
		decoded, err := hex.DecodeString(raw)
		if err == nil {
			effective = decoded
		}
	}
	if len(effective) < minBytes {
		return fmt.Errorf("%w: %s key material has %d effective bytes, below required minimum %d bytes (ADR-0024)", ErrInvalidValue, name, len(effective), minBytes)
	}
	if allBytesIdentical(effective) {
		return fmt.Errorf("%w: %s key material must not be a uniform zero-entropy placeholder (ADR-0024)", ErrInvalidValue, name)
	}
	return nil
}

func isEvenASCIIHex(s string) bool {
	if len(s) == 0 || len(s)%2 != 0 {
		return false
	}
	for i := range len(s) {
		c := s[i]
		isDigit := c >= '0' && c <= '9'
		isLower := c >= 'a' && c <= 'f'
		isUpper := c >= 'A' && c <= 'F'
		if !isDigit && !isLower && !isUpper {
			return false
		}
	}
	return true
}

func allBytesIdentical(b []byte) bool {
	if len(b) == 0 {
		return true
	}
	first := b[0]
	for _, v := range b[1:] {
		if v != first {
			return false
		}
	}
	return true
}
