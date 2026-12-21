// SPDX-License-Identifier: BSD-3-Clause

package config

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"
	"unicode/utf8"

	sharedcfg "github.com/ladrost/princesspink/libs/config"
	"github.com/ladrost/princesspink/libs/crypto"
)

const (
	// MinArgon2MemoryKiB is the OWASP minimum Argon2id memory cost (64 MiB = 65536 KiB; ADR-0010).
	MinArgon2MemoryKiB uint32 = 65536

	// MinArgon2Time is the OWASP minimum Argon2id iteration count (ADR-0010).
	MinArgon2Time uint32 = 3

	// MinArgon2Parallelism is the OWASP minimum Argon2id parallelism degree (ADR-0010).
	MinArgon2Parallelism uint8 = 2

	// MinArgon2SaltLength is the minimum CSPRNG salt length in bytes (ADR-0010).
	MinArgon2SaltLength uint32 = 16

	// MinArgon2KeyLength is the minimum derived key length in bytes (ADR-0010).
	MinArgon2KeyLength uint32 = 32

	// MinAccessTokenTTL is the shortest permitted access JWT lifetime.
	MinAccessTokenTTL = time.Minute

	// MaxAccessTokenTTL caps access JWT lifetimes to 15 minutes (ADR-0010).
	MaxAccessTokenTTL = 15 * time.Minute

	// Caps fresh MFA step-up validity to 5 minutes (ADR-0016, ADR-0025).
	maxMFAStepUpAge = 5 * time.Minute

	// Lowest GDPR Art. 8 digital age of consent permitted in the EU.
	minGDPRAgeYears = 13

	// Caps the configurable digital age attestation threshold.
	maxGDPRAgeYears = 21

	// Bounds Art. 17 erasure grace period strictly below
	// the 30-day statutory Art. 12(3) deadline (ADR-0025).
	maxGDPRErasureGracePeriod = 29 * 24 * time.Hour

	// Bounds Art. 15/20 encrypted export artifact retention (ADR-0025).
	maxGDPRExportTTL = 7 * 24 * time.Hour

	// Minimum security accountability log retention window.
	minGDPRAuditRetentionDays = 30

	// Caps Art. 17(3)(e) banned-user legal holds (3 years max).
	maxGDPRBanHoldRetentionDays = 1095

	// Default expired auth token retention before gdpr-sweep purge (ADR-0025).
	defaultGDPRExpiredTokenRetentionDays = 7

	// Default terminal GM promotion/invitation note retention before gdpr-sweep scrub (ADR-0025).
	defaultGDPRTerminalNoteRetentionDays = 90

	// Default background gdpr-sweep polling interval in `user-admin serve`.
	defaultGDPRSweepInterval = 5 * time.Minute

	// Default and upper bound for per-batch FOR UPDATE SKIP LOCKED gdpr-sweep operations.
	defaultGDPRSweepBatchSize = 100
	maxGDPRSweepBatchSize     = 1000

	// Bounds a single transactional outbox poll batch.
	maxOutboxBatchSize = 1000

	// Bounds synchronous upstream gRPC RPC calls.
	maxUpstreamCallTimeout = 60 * time.Second

	// Enforces ADR-0017's >= 20-character
	// high-entropy temporary bootstrap password requirement in cloud tiers.
	minCloudBootstrapPasswordRunes = 20

	// DefaultBreakGlassPresenceTTL is the fallback Eco Modus presence window
	// used by the minimal `user-admin admin-recover-mfa` CLI Job.
	DefaultBreakGlassPresenceTTL = 17 * time.Minute
)

// Argon2Config configures OWASP-compliant Argon2id password hashing and
// concurrency bounding to prevent OOM during credential-stuffing bursts (ADR-0010).
type Argon2Config struct {
	// MemoryKiB sets Argon2id memory usage in KiB (minimum 65536 KiB = 64 MiB).
	MemoryKiB uint32 `env:"ARGON2_MEMORY_KIB" default:"65536"`

	// Time sets the Argon2id iteration count (minimum 3).
	Time uint32 `env:"ARGON2_TIME" default:"3"`

	// Parallelism sets the Argon2id thread count (minimum 2).
	Parallelism uint8 `env:"ARGON2_PARALLELISM" default:"2"`

	// SaltLength sets the crypto/rand salt byte length (minimum 16).
	SaltLength uint32 `env:"ARGON2_SALT_LENGTH" default:"16"`

	// KeyLength sets the derived key length in bytes (minimum 32).
	KeyLength uint32 `env:"ARGON2_KEY_LENGTH" default:"32"`

	// MaxConcurrent bounds simultaneous Argon2id derivations per pod (>= 1).
	MaxConcurrent int `env:"ARGON2_MAX_CONCURRENT" default:"4"`
}

// Validate enforces OWASP Argon2id security minimums and concurrency bounds.
func (c Argon2Config) Validate() error {
	var errs []error
	if c.MemoryKiB < MinArgon2MemoryKiB {
		errs = append(errs, fmt.Errorf("%w: ARGON2_MEMORY_KIB must be >= %d KiB (got %d)", sharedcfg.ErrInvalidValue, MinArgon2MemoryKiB, c.MemoryKiB))
	}
	if c.Time < MinArgon2Time {
		errs = append(errs, fmt.Errorf("%w: ARGON2_TIME must be >= %d (got %d)", sharedcfg.ErrInvalidValue, MinArgon2Time, c.Time))
	}
	if c.Parallelism < MinArgon2Parallelism {
		errs = append(errs, fmt.Errorf("%w: ARGON2_PARALLELISM must be >= %d (got %d)", sharedcfg.ErrInvalidValue, MinArgon2Parallelism, c.Parallelism))
	}
	if c.SaltLength < MinArgon2SaltLength {
		errs = append(errs, fmt.Errorf("%w: ARGON2_SALT_LENGTH must be >= %d (got %d)", sharedcfg.ErrInvalidValue, MinArgon2SaltLength, c.SaltLength))
	}
	if c.KeyLength < MinArgon2KeyLength {
		errs = append(errs, fmt.Errorf("%w: ARGON2_KEY_LENGTH must be >= %d (got %d)", sharedcfg.ErrInvalidValue, MinArgon2KeyLength, c.KeyLength))
	}
	if c.MaxConcurrent < 1 {
		errs = append(errs, fmt.Errorf("%w: ARGON2_MAX_CONCURRENT must be >= 1 (got %d)", sharedcfg.ErrInvalidValue, c.MaxConcurrent))
	}
	return errors.Join(errs...)
}

// JWTConfig configures short-lived FIPS 204 ML-DSA-65 (with optional
// transitional Ed25519) access JWT signing and rotating refresh token TTLs
// (ADR-0010, ADR-0024).
type JWTConfig struct {
	// SigningKeyFile points to the mounted ML-DSA-65/87 private signing key PEM
	// (Azure Key Vault Managed HSM CSI in cloud; mandatory for cloud serve).
	SigningKeyFile string `env:"JWT_SIGNING_KEY_FILE"`

	// SigningKey holds the loaded private signing key material via *_FILE
	// indirection and is unconditionally redacted in logs, JSON, and fmt output.
	SigningKey sharedcfg.Secret `env:"JWT_SIGNING_KEY"`

	// SigningAlgorithm selects the primary FIPS 204 ML-DSA parameter set
	// ("ML-DSA-65" or "ML-DSA-87"; default "ML-DSA-65").
	SigningAlgorithm string `env:"JWT_SIGNING_ALG" default:"ML-DSA-65"`

	// TransitionalEd25519KeyFile optionally points to a transitional Ed25519
	// private key PEM co-published in GetJWKS during migration (ADR-0024).
	TransitionalEd25519KeyFile string `env:"JWT_TRANSITIONAL_ED25519_KEY_FILE"`

	// TransitionalEd25519Key holds optional transitional Ed25519 key material
	// loaded via *_FILE indirection and unconditionally redacted.
	TransitionalEd25519Key sharedcfg.Secret `env:"JWT_TRANSITIONAL_ED25519_KEY"`

	// Issuer is the JWT "iss" claim emitted by user-admin.
	Issuer string `env:"JWT_ISSUER" default:"princesspink-user-admin"`

	// Audience is the JWT "aud" claim expected by edge and backend verifiers.
	Audience string `env:"JWT_AUDIENCE" default:"princesspink-platform"`

	// AccessTokenTTL bounds short-lived access JWTs (1m..15m; default 15m).
	AccessTokenTTL time.Duration `env:"JWT_ACCESS_TOKEN_TTL" default:"15m"`

	// RefreshTokenTTL bounds rotating opaque refresh token sessions (default 168h).
	RefreshTokenTTL time.Duration `env:"JWT_REFRESH_TOKEN_TTL" default:"168h"`
}

// LogValue implements [slog.LogValuer], emitting strictly non-secret JWT
// metadata while redacting private key values.
func (c JWTConfig) LogValue() slog.Value {
	return slog.GroupValue(
		slog.String("signing_algorithm", c.SigningAlgorithm),
		slog.String("signing_key_file", c.SigningKeyFile),
		slog.Any("signing_key", c.SigningKey),
		slog.String("transitional_ed25519_key_file", c.TransitionalEd25519KeyFile),
		slog.Any("transitional_ed25519_key", c.TransitionalEd25519Key),
		slog.String("issuer", c.Issuer),
		slog.String("audience", c.Audience),
		slog.Duration("access_token_ttl", c.AccessTokenTTL),
		slog.Duration("refresh_token_ttl", c.RefreshTokenTTL),
	)
}

// Validate checks JWT algorithm, path safety, issuer/audience, and TTL bounds.
func (c JWTConfig) Validate() error {
	var errs []error
	if strings.ContainsRune(c.SigningKeyFile, 0) {
		errs = append(errs, fmt.Errorf("%w: JWT_SIGNING_KEY_FILE must not contain NUL bytes", sharedcfg.ErrInvalidValue))
	}
	if strings.ContainsRune(c.TransitionalEd25519KeyFile, 0) {
		errs = append(errs, fmt.Errorf("%w: JWT_TRANSITIONAL_ED25519_KEY_FILE must not contain NUL bytes", sharedcfg.ErrInvalidValue))
	}
	if _, err := crypto.ParseSignatureAlgorithm(c.SigningAlgorithm); err != nil {
		errs = append(errs, fmt.Errorf("%w: JWT_SIGNING_ALG %q must be ML-DSA-65 or ML-DSA-87", sharedcfg.ErrInvalidValue, c.SigningAlgorithm))
	}
	if strings.TrimSpace(c.Issuer) == "" {
		errs = append(errs, fmt.Errorf("%w: JWT_ISSUER must not be empty", sharedcfg.ErrInvalidValue))
	}
	if strings.TrimSpace(c.Audience) == "" {
		errs = append(errs, fmt.Errorf("%w: JWT_AUDIENCE must not be empty", sharedcfg.ErrInvalidValue))
	}
	if c.AccessTokenTTL < MinAccessTokenTTL || c.AccessTokenTTL > MaxAccessTokenTTL {
		errs = append(errs, fmt.Errorf("%w: JWT_ACCESS_TOKEN_TTL must be in [%s, %s] (got %s)", sharedcfg.ErrInvalidValue, MinAccessTokenTTL, MaxAccessTokenTTL, c.AccessTokenTTL))
	}
	if c.RefreshTokenTTL <= c.AccessTokenTTL {
		errs = append(errs, fmt.Errorf("%w: JWT_REFRESH_TOKEN_TTL (%s) must exceed JWT_ACCESS_TOKEN_TTL (%s)", sharedcfg.ErrInvalidValue, c.RefreshTokenTTL, c.AccessTokenTTL))
	}
	return errors.Join(errs...)
}

// ValidateForEnvironment enforces mandatory file-mounted JWT signing keys in
// cloud environments (dev, staging, and prod; ADR-0006, ADR-0024).
func (c JWTConfig) ValidateForEnvironment(env sharedcfg.Environment) error {
	if !env.IsCloud() {
		return nil
	}
	var errs []error
	if strings.TrimSpace(c.SigningKeyFile) == "" {
		errs = append(errs, fmt.Errorf("%w: JWT_SIGNING_KEY_FILE must mount an ML-DSA key file in cloud environment %q", sharedcfg.ErrInsecureCloudConfig, env))
	} else if c.SigningKey.IsEmpty() {
		errs = append(errs, fmt.Errorf("%w: JWT_SIGNING_KEY_FILE %q loaded empty key material in cloud environment %q", sharedcfg.ErrInvalidValue, c.SigningKeyFile, env))
	}
	if !c.TransitionalEd25519Key.IsEmpty() && strings.TrimSpace(c.TransitionalEd25519KeyFile) == "" {
		errs = append(errs, fmt.Errorf("%w: JWT_TRANSITIONAL_ED25519_KEY must be mounted via JWT_TRANSITIONAL_ED25519_KEY_FILE in cloud environment %q", sharedcfg.ErrInsecureCloudConfig, env))
	}
	return errors.Join(errs...)
}

// AuthPolicyConfig configures role-gated MFA mandates, email verification,
// brute-force lockout, fresh MFA step-up windows, and Eco Modus session
// presence parameters (ADR-0010, ADR-0015, ADR-0016, ADR-0018).
type AuthPolicyConfig struct {
	// WebAuthnAllowedOrigins configures the allowed browser origins for WebAuthn ceremonies.
	WebAuthnAllowedOrigins []string `env:"AUTH_WEBAUTHN_ALLOWED_ORIGINS" default:"http://localhost:8080"`

	// TOTPIssuer sets the RFC 6238 otpauth:// issuer name displayed in authenticator apps.
	TOTPIssuer string `env:"AUTH_TOTP_ISSUER" default:"PrincessPink"`

	// WebAuthnRPID configures the WebAuthn Relying Party identifier (effective domain).
	WebAuthnRPID string `env:"AUTH_WEBAUTHN_RP_ID" default:"localhost"`

	// WebAuthnRPName configures the human-readable WebAuthn Relying Party name.
	WebAuthnRPName string `env:"AUTH_WEBAUTHN_RP_NAME" default:"PrincessPink"`

	// LockoutDuration sets the base account lockout duration after repeated failed logins.
	LockoutDuration time.Duration `env:"AUTH_LOCKOUT_DURATION" default:"15m"`

	// MFAStepUpMaxAge bounds fresh MFA step-up verification for high-impact
	// SysAdmin and GDPR DSR actions (must be in (0, 5m]; ADR-0016, ADR-0025).
	MFAStepUpMaxAge time.Duration `env:"AUTH_MFA_STEP_UP_MAX_AGE" default:"5m"`

	// SessionPresenceGrace extends active role presence beyond access_jwt_ttl
	// for Eco Modus two-state presence tracking (ADR-0018).
	SessionPresenceGrace time.Duration `env:"AUTH_SESSION_PRESENCE_GRACE" default:"2m"`

	// GmPromotionTTL bounds how long a peer GM promotion request stays PENDING.
	GmPromotionTTL time.Duration `env:"GM_PROMOTION_REQUEST_TTL" default:"168h"`

	// GroupInvitationTTL bounds how long a GM-issued Group invitation token stays PENDING.
	GroupInvitationTTL time.Duration `env:"GROUP_INVITATION_TTL" default:"168h"`

	// EmailVerificationTTL controls how long a single-use email verification token stays valid.
	EmailVerificationTTL time.Duration `env:"AUTH_EMAIL_VERIFICATION_TTL" default:"24h"`

	// PasswordResetTTL controls how long a single-use password reset token stays valid.
	PasswordResetTTL time.Duration `env:"AUTH_PASSWORD_RESET_TTL" default:"1h"`

	// MFAChallengeTTL controls how long an interactive login MFA or WebAuthn challenge stays valid.
	MFAChallengeTTL time.Duration `env:"AUTH_MFA_CHALLENGE_TTL" default:"5m"`

	// PrewarmTTL controls the Eco Modus pre-warm lease emitted while a user enters MFA (ADR-0018).
	PrewarmTTL time.Duration `env:"AUTH_ECO_PREWARM_TTL" default:"90s"`

	// MaxFailedLoginAttempts caps consecutive failed logins before progressive lockout.
	MaxFailedLoginAttempts int16 `env:"AUTH_MAX_FAILED_LOGIN_ATTEMPTS" default:"5"`

	// RequireAdminMFA enforces mandatory MFA for SYSTEM_ADMIN accounts
	// (strictly required true in dev, staging, and prod).
	RequireAdminMFA bool `env:"REQUIRE_ADMIN_MFA" default:"true"`

	// RequireGMMFA enforces MFA for GAME_MASTER accounts and peer GM promotions
	// (enforced true in staging and prod).
	RequireGMMFA bool `env:"REQUIRE_GM_MFA" default:"false"`

	// RequireScientistMFA enforces MFA for self-registered SCIENTIST accounts
	// (enforced true in staging and prod; ADR-0015).
	RequireScientistMFA bool `env:"REQUIRE_SCIENTIST_MFA" default:"false"`

	// RequireEmailVerification requires email verification for newly registered
	// PLAYER and SCIENTIST accounts (enforced true in staging and prod).
	RequireEmailVerification bool `env:"REQUIRE_EMAIL_VERIFICATION" default:"false"`

	// WebAuthnRequireUserVerification mandates authenticator user verification (UV) when true.
	WebAuthnRequireUserVerification bool `env:"AUTH_WEBAUTHN_REQUIRE_UV" default:"false"`
}

// Validate checks environment-independent authentication and governance bounds.
func (c AuthPolicyConfig) Validate() error {
	var errs []error
	if c.MaxFailedLoginAttempts < 1 {
		errs = append(errs, fmt.Errorf("%w: AUTH_MAX_FAILED_LOGIN_ATTEMPTS must be >= 1 (got %d)", sharedcfg.ErrInvalidValue, c.MaxFailedLoginAttempts))
	}
	if c.LockoutDuration <= 0 {
		errs = append(errs, fmt.Errorf("%w: AUTH_LOCKOUT_DURATION must be > 0 (got %s)", sharedcfg.ErrInvalidValue, c.LockoutDuration))
	}
	if c.MFAStepUpMaxAge <= 0 || c.MFAStepUpMaxAge > maxMFAStepUpAge {
		errs = append(errs, fmt.Errorf("%w: AUTH_MFA_STEP_UP_MAX_AGE must be in (0, %s] (got %s)", sharedcfg.ErrInvalidValue, maxMFAStepUpAge, c.MFAStepUpMaxAge))
	}
	if c.SessionPresenceGrace <= 0 {
		errs = append(errs, fmt.Errorf("%w: AUTH_SESSION_PRESENCE_GRACE must be > 0 (got %s)", sharedcfg.ErrInvalidValue, c.SessionPresenceGrace))
	}
	if c.GmPromotionTTL <= 0 {
		errs = append(errs, fmt.Errorf("%w: GM_PROMOTION_REQUEST_TTL must be > 0 (got %s)", sharedcfg.ErrInvalidValue, c.GmPromotionTTL))
	}
	if c.GroupInvitationTTL < time.Hour || c.GroupInvitationTTL > 30*24*time.Hour {
		errs = append(errs, fmt.Errorf("%w: GROUP_INVITATION_TTL must be in [1h, 720h] (got %s)", sharedcfg.ErrInvalidValue, c.GroupInvitationTTL))
	}
	if c.EmailVerificationTTL < 5*time.Minute || c.EmailVerificationTTL > 7*24*time.Hour {
		errs = append(errs, fmt.Errorf("%w: AUTH_EMAIL_VERIFICATION_TTL must be in [5m, 168h] (got %s)", sharedcfg.ErrInvalidValue, c.EmailVerificationTTL))
	}
	if c.PasswordResetTTL < 5*time.Minute || c.PasswordResetTTL > 24*time.Hour {
		errs = append(errs, fmt.Errorf("%w: AUTH_PASSWORD_RESET_TTL must be in [5m, 24h] (got %s)", sharedcfg.ErrInvalidValue, c.PasswordResetTTL))
	}
	if c.MFAChallengeTTL < 30*time.Second || c.MFAChallengeTTL > 15*time.Minute {
		errs = append(errs, fmt.Errorf("%w: AUTH_MFA_CHALLENGE_TTL must be in [30s, 15m] (got %s)", sharedcfg.ErrInvalidValue, c.MFAChallengeTTL))
	}
	if c.PrewarmTTL < 10*time.Second || c.PrewarmTTL > 5*time.Minute {
		errs = append(errs, fmt.Errorf("%w: AUTH_ECO_PREWARM_TTL must be in [10s, 5m] (got %s)", sharedcfg.ErrInvalidValue, c.PrewarmTTL))
	}
	if strings.TrimSpace(c.TOTPIssuer) == "" {
		errs = append(errs, fmt.Errorf("%w: AUTH_TOTP_ISSUER must not be empty", sharedcfg.ErrInvalidValue))
	}
	if strings.TrimSpace(c.WebAuthnRPID) == "" {
		errs = append(errs, fmt.Errorf("%w: AUTH_WEBAUTHN_RP_ID must not be empty", sharedcfg.ErrInvalidValue))
	}
	if strings.TrimSpace(c.WebAuthnRPName) == "" {
		errs = append(errs, fmt.Errorf("%w: AUTH_WEBAUTHN_RP_NAME must not be empty", sharedcfg.ErrInvalidValue))
	}
	if len(c.WebAuthnAllowedOrigins) == 0 {
		errs = append(errs, fmt.Errorf("%w: AUTH_WEBAUTHN_ALLOWED_ORIGINS must contain at least one origin", sharedcfg.ErrInvalidValue))
	}
	return errors.Join(errs...)
}

// ValidateForEnvironment enforces mandatory MFA and verification policies across
// cloud tiers (ADR-0010, ADR-0015, ADR-0016).
func (c AuthPolicyConfig) ValidateForEnvironment(env sharedcfg.Environment) error {
	var errs []error
	if env.IsCloud() && !c.RequireAdminMFA {
		errs = append(errs, fmt.Errorf("%w: REQUIRE_ADMIN_MFA must be true in cloud environment %q (ADR-0010, ADR-0016)", sharedcfg.ErrInsecureCloudConfig, env))
	}
	if env == sharedcfg.EnvironmentStaging || env == sharedcfg.EnvironmentProd {
		if !c.RequireGMMFA {
			errs = append(errs, fmt.Errorf("%w: REQUIRE_GM_MFA must be true in %q environment (ADR-0010)", sharedcfg.ErrInsecureCloudConfig, env))
		}
		if !c.RequireScientistMFA {
			errs = append(errs, fmt.Errorf("%w: REQUIRE_SCIENTIST_MFA must be true in %q environment (ADR-0015)", sharedcfg.ErrInsecureCloudConfig, env))
		}
		if !c.RequireEmailVerification {
			errs = append(errs, fmt.Errorf("%w: REQUIRE_EMAIL_VERIFICATION must be true in %q environment (ADR-0010)", sharedcfg.ErrInsecureCloudConfig, env))
		}
	}
	return errors.Join(errs...)
}

// GDPRConfig holds typed European GDPR (Regulation (EU) 2016/679) age-threshold,
// erasure grace-period, export TTL/cooldown, and Art. 5(1)(e) storage-limitation
// retention policies (ADR-0025).
type GDPRConfig struct {
	// MinUserAgeYears sets the Art. 8 boolean digital age-of-consent threshold
	// (default 16; operator-configurable in [13, 21]; zero real birthdates stored).
	MinUserAgeYears int `env:"MIN_USER_AGE_YEARS" default:"16"`

	// ErasureGracePeriod sets the delay before scheduled Art. 17 erasures
	// execute irreversibly (default 168h = 7d; 0s allowed in local/dev; strictly < 30d).
	ErasureGracePeriod time.Duration `env:"GDPR_ERASURE_GRACE_PERIOD" default:"168h"`

	// ExportTTL bounds how long encrypted Art. 15/20 export bundles remain
	// downloadable before payload_enc is purged (default 72h; max 7d).
	ExportTTL time.Duration `env:"GDPR_EXPORT_TTL" default:"72h"`

	// ExportCooldown rate-limits repeated self-service data exports per user
	// (default 24h; 0s allowed in tests).
	ExportCooldown time.Duration `env:"GDPR_EXPORT_COOLDOWN" default:"24h"`

	// SessionRetentionDays sets how long expired or revoked user_admin.sessions
	// rows are kept before gdpr-sweep hard-deletes them (default 30 days).
	SessionRetentionDays int `env:"GDPR_SESSION_RETENTION_DAYS" default:"30"`

	// AuditRetentionDays sets the zero-PII security audit_logs retention period
	// (default 730 days = 2 years; minimum 30 days).
	AuditRetentionDays int `env:"GDPR_AUDIT_RETENTION_DAYS" default:"730"`

	// BanHoldRetentionDays bounds Art. 17(3)(e) anti-evasion retention after a
	// banned user invokes Art. 17 erasure (default 365 days; max 1095 days).
	BanHoldRetentionDays int `env:"GDPR_BAN_HOLD_RETENTION_DAYS" default:"365"`

	// ExpiredTokenRetentionDays sets how many days expired authentication
	// verification, password-reset, and email-change tokens are retained before
	// gdpr-sweep hard-deletes them (default 7 days).
	ExpiredTokenRetentionDays int `env:"GDPR_EXPIRED_TOKEN_RETENTION_DAYS" default:"7"`

	// TerminalNoteRetentionDays sets how many days after resolution/expiry
	// terminal GM promotion notes are retained before gdpr-sweep scrubs them
	// (default 90 days).
	TerminalNoteRetentionDays int `env:"GDPR_TERMINAL_NOTE_RETENTION_DAYS" default:"90"`

	// SweepInterval controls how frequently the background gdpr-sweep worker runs
	// inside `user-admin serve` (default 5m).
	SweepInterval time.Duration `env:"GDPR_SWEEP_INTERVAL" default:"5m"`

	// SweepBatchSize caps rows claimed per FOR UPDATE SKIP LOCKED gdpr-sweep batch
	// (default 100; max 1000).
	SweepBatchSize int `env:"GDPR_SWEEP_BATCH_SIZE" default:"100"`
}

// EffectiveExpiredTokenRetentionDays returns the configured expired-token
// retention window in days, defaulting to 7 days when unset.
func (c GDPRConfig) EffectiveExpiredTokenRetentionDays() int {
	if c.ExpiredTokenRetentionDays <= 0 {
		return defaultGDPRExpiredTokenRetentionDays
	}
	return c.ExpiredTokenRetentionDays
}

// EffectiveTerminalNoteRetentionDays returns the configured terminal-note
// retention window in days, defaulting to 90 days when unset.
func (c GDPRConfig) EffectiveTerminalNoteRetentionDays() int {
	if c.TerminalNoteRetentionDays <= 0 {
		return defaultGDPRTerminalNoteRetentionDays
	}
	return c.TerminalNoteRetentionDays
}

// EffectiveSweepInterval returns the configured background gdpr-sweep interval,
// defaulting to 5 minutes when unset.
func (c GDPRConfig) EffectiveSweepInterval() time.Duration {
	if c.SweepInterval <= 0 {
		return defaultGDPRSweepInterval
	}
	return c.SweepInterval
}

// EffectiveSweepBatchSize returns the configured gdpr-sweep batch size,
// defaulting to 100 rows when unset.
func (c GDPRConfig) EffectiveSweepBatchSize() int {
	if c.SweepBatchSize <= 0 {
		return defaultGDPRSweepBatchSize
	}
	return c.SweepBatchSize
}

// Validate enforces statutory GDPR bounds on age thresholds, grace periods,
// export TTLs, and retention schedules (ADR-0025).
func (c GDPRConfig) Validate() error {
	var errs []error
	if c.MinUserAgeYears < minGDPRAgeYears || c.MinUserAgeYears > maxGDPRAgeYears {
		errs = append(errs, fmt.Errorf("%w: MIN_USER_AGE_YEARS must be in [%d, %d] (got %d)", sharedcfg.ErrInvalidValue, minGDPRAgeYears, maxGDPRAgeYears, c.MinUserAgeYears))
	}
	if c.ErasureGracePeriod < 0 || c.ErasureGracePeriod > maxGDPRErasureGracePeriod {
		errs = append(errs, fmt.Errorf("%w: GDPR_ERASURE_GRACE_PERIOD must be in [0s, %s] (got %s)", sharedcfg.ErrInvalidValue, maxGDPRErasureGracePeriod, c.ErasureGracePeriod))
	}
	if c.ExportTTL <= 0 || c.ExportTTL > maxGDPRExportTTL {
		errs = append(errs, fmt.Errorf("%w: GDPR_EXPORT_TTL must be in (0s, %s] (got %s)", sharedcfg.ErrInvalidValue, maxGDPRExportTTL, c.ExportTTL))
	}
	if c.ExportCooldown < 0 {
		errs = append(errs, fmt.Errorf("%w: GDPR_EXPORT_COOLDOWN must be >= 0s (got %s)", sharedcfg.ErrInvalidValue, c.ExportCooldown))
	}
	if c.SessionRetentionDays < 1 {
		errs = append(errs, fmt.Errorf("%w: GDPR_SESSION_RETENTION_DAYS must be >= 1 (got %d)", sharedcfg.ErrInvalidValue, c.SessionRetentionDays))
	}
	if c.AuditRetentionDays < minGDPRAuditRetentionDays {
		errs = append(errs, fmt.Errorf("%w: GDPR_AUDIT_RETENTION_DAYS must be >= %d (got %d)", sharedcfg.ErrInvalidValue, minGDPRAuditRetentionDays, c.AuditRetentionDays))
	}
	if c.BanHoldRetentionDays < 1 || c.BanHoldRetentionDays > maxGDPRBanHoldRetentionDays {
		errs = append(errs, fmt.Errorf("%w: GDPR_BAN_HOLD_RETENTION_DAYS must be in [1, %d] (got %d)", sharedcfg.ErrInvalidValue, maxGDPRBanHoldRetentionDays, c.BanHoldRetentionDays))
	}
	if c.ExpiredTokenRetentionDays < 0 {
		errs = append(errs, fmt.Errorf("%w: GDPR_EXPIRED_TOKEN_RETENTION_DAYS must be >= 0 (got %d)", sharedcfg.ErrInvalidValue, c.ExpiredTokenRetentionDays))
	}
	if c.TerminalNoteRetentionDays < 0 {
		errs = append(errs, fmt.Errorf("%w: GDPR_TERMINAL_NOTE_RETENTION_DAYS must be >= 0 (got %d)", sharedcfg.ErrInvalidValue, c.TerminalNoteRetentionDays))
	}
	if c.SweepInterval < 0 {
		errs = append(errs, fmt.Errorf("%w: GDPR_SWEEP_INTERVAL must be >= 0s (got %s)", sharedcfg.ErrInvalidValue, c.SweepInterval))
	}
	if c.SweepBatchSize < 0 || c.SweepBatchSize > maxGDPRSweepBatchSize {
		errs = append(errs, fmt.Errorf("%w: GDPR_SWEEP_BATCH_SIZE must be in [0, %d] (got %d)", sharedcfg.ErrInvalidValue, maxGDPRSweepBatchSize, c.SweepBatchSize))
	}
	return errors.Join(errs...)
}

// OutboxConfig configures the transactional outbox relay worker publishing
// decrypted user_admin.outbox_events to NATS JetStream (ADR-0005, ADR-0024).
type OutboxConfig struct {
	// PollInterval controls how frequently the worker polls for unpublished rows.
	PollInterval time.Duration `env:"OUTBOX_POLL_INTERVAL" default:"500ms"`

	// BatchSize caps rows claimed per FOR UPDATE SKIP LOCKED transaction ([1, 1000]).
	BatchSize int `env:"OUTBOX_BATCH_SIZE" default:"100"`

	// PublishTimeout bounds each JetStream publish acknowledgement.
	PublishTimeout time.Duration `env:"OUTBOX_PUBLISH_TIMEOUT" default:"5s"`

	// StreamName identifies the target NATS JetStream stream (default "USERS_GOVERNANCE").
	StreamName string `env:"OUTBOX_STREAM_NAME" default:"USERS_GOVERNANCE"`
}

// Validate checks positive outbox intervals, batch bounds, and stream name.
func (c OutboxConfig) Validate() error {
	var errs []error
	if c.PollInterval <= 0 {
		errs = append(errs, fmt.Errorf("%w: OUTBOX_POLL_INTERVAL must be > 0 (got %s)", sharedcfg.ErrInvalidValue, c.PollInterval))
	}
	if c.BatchSize < 1 || c.BatchSize > maxOutboxBatchSize {
		errs = append(errs, fmt.Errorf("%w: OUTBOX_BATCH_SIZE must be in [1, %d] (got %d)", sharedcfg.ErrInvalidValue, maxOutboxBatchSize, c.BatchSize))
	}
	if c.PublishTimeout <= 0 {
		errs = append(errs, fmt.Errorf("%w: OUTBOX_PUBLISH_TIMEOUT must be > 0 (got %s)", sharedcfg.ErrInvalidValue, c.PublishTimeout))
	}
	if strings.TrimSpace(c.StreamName) == "" {
		errs = append(errs, fmt.Errorf("%w: OUTBOX_STREAM_NAME must not be empty", sharedcfg.ErrInvalidValue))
	}
	return errors.Join(errs...)
}

// UpstreamClientsConfig configures outbound Post-Quantum Hybrid mTLS gRPC
// clients calling Phase 2 backend microservices (character-registry,
// chat-service, and website-service) from `user-admin serve` (ADR-0010,
// ADR-0012, ADR-0024, ADR-0025).
type UpstreamClientsConfig struct {
	// CharacterRegistryTarget is the host:port endpoint for services/character-registry.
	CharacterRegistryTarget string `env:"CHARACTER_REGISTRY_GRPC_TARGET"`

	// ChatServiceTarget is the host:port endpoint for services/chat-service.
	ChatServiceTarget string `env:"CHAT_SERVICE_GRPC_TARGET"`

	// WebsiteServiceTarget is the host:port endpoint for services/website-service.
	WebsiteServiceTarget string `env:"WEBSITE_SERVICE_GRPC_TARGET"`

	// CharacterRegistryCallTimeout bounds individual synchronous
	// CharacterOwnershipVerifier RPC calls (default 5s).
	CharacterRegistryCallTimeout time.Duration `env:"CHARACTER_REGISTRY_CALL_TIMEOUT" default:"5s"`

	// ExportCollectorCallTimeout bounds individual federated GDPR Art. 15/20
	// CollectUserDataExport RPC calls and overall fan-out (default 5s).
	ExportCollectorCallTimeout time.Duration `env:"GDPR_EXPORT_COLLECTOR_CALL_TIMEOUT" default:"5s"`

	// ClientTLSEnabled overrides TLS enablement for outbound upstream gRPC dials
	// (defaults to ServerConfig.TLSEnabled when unset; mandatory true in cloud).
	ClientTLSEnabled *bool `env:"GRPC_CLIENT_TLS_ENABLED"`

	// ClientMTLSEnabled overrides mutual TLS client authentication for outbound
	// gRPC dials (defaults to ServerConfig.MTLSEnabled; mandatory true in cloud).
	ClientMTLSEnabled *bool `env:"GRPC_CLIENT_MTLS_ENABLED"`

	// ClientTLSMinVersion overrides minimum TLS protocol version ("1.3" enforced in cloud).
	ClientTLSMinVersion string `env:"GRPC_CLIENT_TLS_MIN_VERSION"`

	// ClientTLSCertFile overrides the PEM client certificate path for mTLS.
	ClientTLSCertFile string `env:"GRPC_CLIENT_TLS_CERT_FILE"`

	// ClientTLSKeyFile overrides the PEM client private key path for mTLS.
	ClientTLSKeyFile string `env:"GRPC_CLIENT_TLS_KEY_FILE"`

	// ClientTLSCAFile overrides the PEM CA bundle verifying upstream servers.
	ClientTLSCAFile string `env:"GRPC_CLIENT_TLS_CA_FILE"`

	// ClientTLSServerName optionally overrides expected upstream TLS ServerName.
	ClientTLSServerName string `env:"GRPC_CLIENT_TLS_SERVER_NAME"`
}

// Validate checks upstream timeout bounds, string path hygiene, and TLS cert/key pairing.
func (c UpstreamClientsConfig) Validate() error {
	var errs []error
	if c.CharacterRegistryCallTimeout <= 0 || c.CharacterRegistryCallTimeout > maxUpstreamCallTimeout {
		errs = append(errs, fmt.Errorf("%w: CHARACTER_REGISTRY_CALL_TIMEOUT must be in (0s, %s] (got %s)", sharedcfg.ErrInvalidValue, maxUpstreamCallTimeout, c.CharacterRegistryCallTimeout))
	}
	if c.ExportCollectorCallTimeout <= 0 || c.ExportCollectorCallTimeout > maxUpstreamCallTimeout {
		errs = append(errs, fmt.Errorf("%w: GDPR_EXPORT_COLLECTOR_CALL_TIMEOUT must be in (0s, %s] (got %s)", sharedcfg.ErrInvalidValue, maxUpstreamCallTimeout, c.ExportCollectorCallTimeout))
	}
	for name, val := range map[string]string{
		"CHARACTER_REGISTRY_GRPC_TARGET": c.CharacterRegistryTarget,
		"CHAT_SERVICE_GRPC_TARGET":       c.ChatServiceTarget,
		"WEBSITE_SERVICE_GRPC_TARGET":    c.WebsiteServiceTarget,
		"GRPC_CLIENT_TLS_MIN_VERSION":    c.ClientTLSMinVersion,
		"GRPC_CLIENT_TLS_CERT_FILE":      c.ClientTLSCertFile,
		"GRPC_CLIENT_TLS_KEY_FILE":       c.ClientTLSKeyFile,
		"GRPC_CLIENT_TLS_CA_FILE":        c.ClientTLSCAFile,
		"GRPC_CLIENT_TLS_SERVER_NAME":    c.ClientTLSServerName,
	} {
		if strings.ContainsRune(val, 0) {
			errs = append(errs, fmt.Errorf("%w: %s must not contain NUL bytes", sharedcfg.ErrInvalidValue, name))
		}
	}
	hasCert := strings.TrimSpace(c.ClientTLSCertFile) != ""
	hasKey := strings.TrimSpace(c.ClientTLSKeyFile) != ""
	if hasCert != hasKey {
		errs = append(errs, fmt.Errorf("%w: GRPC_CLIENT_TLS_CERT_FILE and GRPC_CLIENT_TLS_KEY_FILE must both be set when enabling mTLS client certs", sharedcfg.ErrInvalidValue))
	}
	return errors.Join(errs...)
}

// ValidateForEnvironment enforces mandatory Phase 2 upstream gRPC targets and
// TLS 1.3 mTLS transport requirements across cloud environments (dev, staging,
// prod; ADR-0010, ADR-0012, ADR-0024, ADR-0025).
func (c UpstreamClientsConfig) ValidateForEnvironment(env sharedcfg.Environment) error {
	if !env.IsCloud() {
		return nil
	}
	var errs []error
	if strings.TrimSpace(c.CharacterRegistryTarget) == "" {
		errs = append(errs, fmt.Errorf("%w: CHARACTER_REGISTRY_GRPC_TARGET is required in cloud environment %q", sharedcfg.ErrMissingRequired, env))
	}
	if strings.TrimSpace(c.ChatServiceTarget) == "" {
		errs = append(errs, fmt.Errorf("%w: CHAT_SERVICE_GRPC_TARGET is required in cloud environment %q", sharedcfg.ErrMissingRequired, env))
	}
	if strings.TrimSpace(c.WebsiteServiceTarget) == "" {
		errs = append(errs, fmt.Errorf("%w: WEBSITE_SERVICE_GRPC_TARGET is required in cloud environment %q", sharedcfg.ErrMissingRequired, env))
	}
	if c.ClientTLSEnabled != nil && !*c.ClientTLSEnabled {
		errs = append(errs, fmt.Errorf("%w: GRPC_CLIENT_TLS_ENABLED cannot be false in cloud environment %q (ADR-0012)", sharedcfg.ErrInsecureCloudConfig, env))
	}
	if c.ClientMTLSEnabled != nil && !*c.ClientMTLSEnabled {
		errs = append(errs, fmt.Errorf("%w: GRPC_CLIENT_MTLS_ENABLED cannot be false in cloud environment %q (ADR-0012)", sharedcfg.ErrInsecureCloudConfig, env))
	}
	if minVer := strings.TrimSpace(c.ClientTLSMinVersion); minVer != "" && minVer != "1.3" {
		errs = append(errs, fmt.Errorf("%w: GRPC_CLIENT_TLS_MIN_VERSION must be 1.3 in cloud environment %q", sharedcfg.ErrInsecureCloudConfig, env))
	}
	return errors.Join(errs...)
}

// Config is the complete runtime configuration for the user-admin serving
// process (`user-admin serve`), embedding all mandatory libs/config blocks
// plus user-admin security, JWT, role-governance, GDPR, and outbox settings.
type Config struct {
	// Service identifies service name, namespace, and deployment environment.
	Service sharedcfg.ServiceInfo

	// Server configures gRPC/HTTP/admin ports, timeouts, and PQ Hybrid mTLS.
	Server sharedcfg.ServerConfig

	// Postgres configures PostgreSQL 19+ pgxpool connectivity and AIO guardrails.
	Postgres sharedcfg.PostgresConfig

	// Encryption configures user-admin's isolated Root KEK (USER_ADMIN_KEK_FILE),
	// blind-index key, AEAD cipher, and PQ TLS enforcement (ADR-0024).
	Encryption sharedcfg.EncryptionConfig `envPrefix:"USER_ADMIN_"`

	// NATS configures NATS JetStream connectivity and cloud PQ Hybrid mTLS.
	NATS sharedcfg.NATSConfig

	// Telemetry configures OpenTelemetry OTLP/gRPC tracing and Prometheus /metrics.
	Telemetry sharedcfg.TelemetryConfig

	// Log configures structured libs/logging output.
	Log sharedcfg.LogConfig

	// EcoMode configures Eco Modus graceful drain and policy parameters.
	EcoMode sharedcfg.EcoModeConfig

	// Argon2 configures OWASP-hardened Argon2id password hashing.
	Argon2 Argon2Config

	// JWT configures ML-DSA-65 (+ optional transitional Ed25519) access JWT signing.
	JWT JWTConfig

	// AuthPolicy configures role/MFA enforcement, verification, and lockout policy.
	AuthPolicy AuthPolicyConfig

	// GDPR configures European GDPR retention, age-threshold, export, and grace policies.
	GDPR GDPRConfig

	// Outbox configures the transactional outbox relay worker.
	Outbox OutboxConfig

	// Upstreams configures outbound mTLS gRPC clients calling character-registry,
	// chat-service, and website-service (ADR-0010, ADR-0012, ADR-0025).
	Upstreams UpstreamClientsConfig
}

// MigrateConfig is the least-privilege configuration subset required by the
// ephemeral `user-admin migrate` Job (ADR-0017), mounting strictly PostgreSQL
// migrator credentials and USER_ADMIN_KEK_FILE without requiring runtime JWT,
// gRPC server, or NATS credentials.
type MigrateConfig struct {
	// Service identifies service name, namespace, and deployment environment.
	Service sharedcfg.ServiceInfo

	// Postgres configures PostgreSQL 19+ migrator connectivity.
	Postgres sharedcfg.PostgresConfig

	// Encryption configures USER_ADMIN_KEK_FILE for user_admin.encryption_keys bootstrap.
	Encryption sharedcfg.EncryptionConfig `envPrefix:"USER_ADMIN_"`

	// Log configures structured libs/logging output.
	Log sharedcfg.LogConfig
}

// BootstrapAdminConfig holds ephemeral first-run SYSTEM_ADMIN setup secrets
// mounted strictly onto the short-lived `user-admin bootstrap` Job via
// libs/config *_FILE indirection (ADR-0006, ADR-0017; never mounted on runtime
// serving pods).
type BootstrapAdminConfig struct {
	// EmailFile points to the mounted file containing the initial SYSTEM_ADMIN email.
	EmailFile string `env:"BOOTSTRAP_ADMIN_EMAIL_FILE"`

	// Email holds the initial SYSTEM_ADMIN email loaded via BOOTSTRAP_ADMIN_EMAIL_FILE
	// (or BOOTSTRAP_ADMIN_EMAIL in local dev) and unconditionally redacted.
	Email sharedcfg.Secret `env:"BOOTSTRAP_ADMIN_EMAIL"`

	// PasswordFile points to the mounted file containing the temporary initial
	// SYSTEM_ADMIN password (mandatory in dev, staging, and prod).
	PasswordFile string `env:"BOOTSTRAP_ADMIN_PASSWORD_FILE"`

	// Password holds the initial SYSTEM_ADMIN password loaded via
	// BOOTSTRAP_ADMIN_PASSWORD_FILE and unconditionally redacted.
	Password sharedcfg.Secret `env:"BOOTSTRAP_ADMIN_PASSWORD"`

	// DisplayName sets the initial SYSTEM_ADMIN display name (default "System Administrator").
	DisplayName string `env:"BOOTSTRAP_ADMIN_DISPLAY_NAME" default:"System Administrator"`

	// ForcePasswordRotation enforces BOOTSTRAP_ONBOARDING_ONLY password rotation
	// on first login (nil defaults to true; strictly required true in cloud).
	ForcePasswordRotation *bool `env:"BOOTSTRAP_FORCE_PASSWORD_ROTATION" default:"true"`
}

// ForcePasswordRotationEnabled reports whether first-login password rotation is
// enforced for the bootstrapped SYSTEM_ADMIN (defaulting to true when unset).
func (c BootstrapAdminConfig) ForcePasswordRotationEnabled() bool {
	return c.ForcePasswordRotation == nil || *c.ForcePasswordRotation
}

// LogValue implements [slog.LogValuer], redacting bootstrap credentials while
// emitting safe file-path and policy metadata.
func (c BootstrapAdminConfig) LogValue() slog.Value {
	return slog.GroupValue(
		slog.String("email_file", c.EmailFile),
		slog.Any("email", c.Email),
		slog.String("password_file", c.PasswordFile),
		slog.Any("password", c.Password),
		slog.String("display_name", c.DisplayName),
		slog.Bool("force_password_rotation", c.ForcePasswordRotationEnabled()),
	)
}

// Validate checks path hygiene and presence of required bootstrap credentials.
func (c BootstrapAdminConfig) Validate() error {
	var errs []error
	if strings.ContainsRune(c.EmailFile, 0) {
		errs = append(errs, fmt.Errorf("%w: BOOTSTRAP_ADMIN_EMAIL_FILE must not contain NUL bytes", sharedcfg.ErrInvalidValue))
	}
	if strings.ContainsRune(c.PasswordFile, 0) {
		errs = append(errs, fmt.Errorf("%w: BOOTSTRAP_ADMIN_PASSWORD_FILE must not contain NUL bytes", sharedcfg.ErrInvalidValue))
	}
	if c.Email.IsEmpty() {
		errs = append(errs, fmt.Errorf("%w: BOOTSTRAP_ADMIN_EMAIL_FILE (or BOOTSTRAP_ADMIN_EMAIL) is required", sharedcfg.ErrMissingRequired))
	}
	if c.Password.IsEmpty() {
		errs = append(errs, fmt.Errorf("%w: BOOTSTRAP_ADMIN_PASSWORD_FILE (or BOOTSTRAP_ADMIN_PASSWORD) is required", sharedcfg.ErrMissingRequired))
	}
	if strings.TrimSpace(c.DisplayName) == "" {
		errs = append(errs, fmt.Errorf("%w: BOOTSTRAP_ADMIN_DISPLAY_NAME must not be empty", sharedcfg.ErrInvalidValue))
	}
	return errors.Join(errs...)
}

// ValidateForEnvironment enforces ADR-0017 mandatory *_FILE secret mounts,
// >= 20-character high-entropy passwords, and forced password rotation across
// all cloud environments (dev, staging, and prod).
func (c BootstrapAdminConfig) ValidateForEnvironment(env sharedcfg.Environment) error {
	if !env.IsCloud() {
		return nil
	}
	var errs []error
	if strings.TrimSpace(c.EmailFile) == "" {
		errs = append(errs, fmt.Errorf("%w: BOOTSTRAP_ADMIN_EMAIL_FILE must be mounted via *_FILE in cloud environment %q (ADR-0017)", sharedcfg.ErrInsecureCloudConfig, env))
	}
	if strings.TrimSpace(c.PasswordFile) == "" {
		errs = append(errs, fmt.Errorf("%w: BOOTSTRAP_ADMIN_PASSWORD_FILE must be mounted via *_FILE in cloud environment %q (ADR-0017)", sharedcfg.ErrInsecureCloudConfig, env))
	}
	if !c.ForcePasswordRotationEnabled() {
		errs = append(errs, fmt.Errorf("%w: BOOTSTRAP_FORCE_PASSWORD_ROTATION must be true in cloud environment %q (ADR-0017)", sharedcfg.ErrInsecureCloudConfig, env))
	}
	if !c.Password.IsEmpty() && utf8.RuneCountInString(c.Password.Expose()) < minCloudBootstrapPasswordRunes {
		errs = append(errs, fmt.Errorf("%w: BOOTSTRAP_ADMIN_PASSWORD must be at least %d characters in cloud environment %q (ADR-0017)", sharedcfg.ErrInvalidValue, minCloudBootstrapPasswordRunes, env))
	}
	return errors.Join(errs...)
}

// BootstrapConfig is the least-privilege configuration subset required by the
// ephemeral `user-admin bootstrap` Job (ADR-0017), mounting PostgreSQL app
// credentials, USER_ADMIN_KEK_FILE, Argon2id settings, and ephemeral
// BOOTSTRAP_ADMIN_*_FILE secrets without requiring JWT, gRPC server, or NATS
// credentials.
type BootstrapConfig struct {
	// Service identifies service name, namespace, and deployment environment.
	Service sharedcfg.ServiceInfo

	// Postgres configures PostgreSQL 19+ runtime connectivity.
	Postgres sharedcfg.PostgresConfig

	// Encryption configures USER_ADMIN_KEK_FILE and blind-index key loading.
	Encryption sharedcfg.EncryptionConfig `envPrefix:"USER_ADMIN_"`

	// Log configures structured libs/logging output.
	Log sharedcfg.LogConfig

	// EcoMode supplies the default Eco Modus profile when seeding eco_mode_policies.
	EcoMode sharedcfg.EcoModeConfig

	// Argon2 configures OWASP-hardened Argon2id hashing for the bootstrap password.
	Argon2 Argon2Config

	// Bootstrap holds ephemeral first-run SYSTEM_ADMIN *_FILE secrets.
	Bootstrap BootstrapAdminConfig
}

// AdminRecoverMFAConfig is the minimal least-privilege configuration subset
// required by the audited two-person private-cluster `user-admin admin-recover-mfa`
// break-glass Job (ADR-0017, docs/SETUP.md §5.3).
type AdminRecoverMFAConfig struct {
	// Service identifies service name, namespace, and deployment environment.
	Service sharedcfg.ServiceInfo

	// Postgres configures PostgreSQL 19+ runtime connectivity.
	Postgres sharedcfg.PostgresConfig

	// Encryption configures USER_ADMIN_KEK_FILE for encrypted audit/outbox writes.
	Encryption sharedcfg.EncryptionConfig `envPrefix:"USER_ADMIN_"`

	// Log configures structured libs/logging output.
	Log sharedcfg.LogConfig

	// SessionPresenceTTL optionally overrides the presence window used when
	// emitting user.session.ended counts for revoked FULL sessions (default 17m).
	SessionPresenceTTL time.Duration `env:"AUTH_BREAK_GLASS_PRESENCE_TTL" default:"17m"`
}

// Validate checks positive break-glass presence window bounds.
func (c AdminRecoverMFAConfig) Validate() error {
	if c.SessionPresenceTTL <= 0 {
		return fmt.Errorf("%w: AUTH_BREAK_GLASS_PRESENCE_TTL must be > 0 (got %s)", sharedcfg.ErrInvalidValue, c.SessionPresenceTTL)
	}
	return nil
}

// Load populates and validates [Config] from process environment variables and
// paired *_FILE secret mounts using libs/config.
func Load(ctx context.Context, opts ...sharedcfg.Option) (Config, error) {
	return sharedcfg.LoadWithOptions[Config](ctx, opts...)
}

// LoadMigrate populates and validates [MigrateConfig] for the `user-admin migrate`
// subcommand using libs/config.
func LoadMigrate(ctx context.Context, opts ...sharedcfg.Option) (MigrateConfig, error) {
	return sharedcfg.LoadWithOptions[MigrateConfig](ctx, opts...)
}

// LoadBootstrap populates and validates [BootstrapConfig] for the one-time
// `user-admin bootstrap` subcommand using libs/config (ADR-0017).
func LoadBootstrap(ctx context.Context, opts ...sharedcfg.Option) (BootstrapConfig, error) {
	return sharedcfg.LoadWithOptions[BootstrapConfig](ctx, opts...)
}

// GDPRSweepConfig is the least-privilege configuration subset required by the
// standalone `user-admin gdpr-sweep` Art. 5(1)(e) retention-enforcement Job
// (ADR-0025), mounting PostgreSQL app credentials, USER_ADMIN_KEK_FILE, Argon2
// tombstone sealing params, and GDPR retention windows without requiring JWT
// signing keys, gRPC server listeners, or NATS credentials.
type GDPRSweepConfig struct {
	// Service identifies service name, namespace, and deployment environment.
	Service sharedcfg.ServiceInfo

	// Postgres configures PostgreSQL 19+ runtime connectivity.
	Postgres sharedcfg.PostgresConfig

	// Encryption configures USER_ADMIN_KEK_FILE for schema/per-user encryption operations.
	Encryption sharedcfg.EncryptionConfig `envPrefix:"USER_ADMIN_"`

	// Log configures structured libs/logging output.
	Log sharedcfg.LogConfig

	// AuthPolicy supplies SessionPresenceGrace and policy bounds for revocation counts.
	AuthPolicy AuthPolicyConfig

	// GDPR configures retention windows, grace period, and sweep batch limits.
	GDPR GDPRConfig

	// Argon2 configures password tombstone sealing parameters on Phase B erasure.
	Argon2 Argon2Config
}

// LoadAdminRecoverMFA populates and validates [AdminRecoverMFAConfig] for the
// break-glass `user-admin admin-recover-mfa` subcommand using libs/config
// (ADR-0017, docs/SETUP.md §5.3).
func LoadAdminRecoverMFA(ctx context.Context, opts ...sharedcfg.Option) (AdminRecoverMFAConfig, error) {
	return sharedcfg.LoadWithOptions[AdminRecoverMFAConfig](ctx, opts...)
}

// LoadGDPRSweep populates and validates [GDPRSweepConfig] for the automated
// `user-admin gdpr-sweep` retention-enforcement CronJob using libs/config
// (ADR-0025).
func LoadGDPRSweep(ctx context.Context, opts ...sharedcfg.Option) (GDPRSweepConfig, error) {
	return sharedcfg.LoadWithOptions[GDPRSweepConfig](ctx, opts...)
}
