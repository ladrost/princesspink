// SPDX-License-Identifier: BSD-3-Clause

// Package crypto implements user-admin's domain cryptographic engine on top of
// PrincessPink's shared quantum-safe cryptography library
// (github.com/ladrost/princesspink/libs/crypto) with strict zero-PII logging
// and secret redaction across all security types (ADR-0006, ADR-0007, ADR-0010,
// ADR-0016, ADR-0024, ADR-0025).
//
// # Subsystems
//
//   - [PasswordHasher]: OWASP-hardened Argon2id password hashing with PHC
//     encoding/parsing, schema-DEK ppenc1 AEAD wrapping bound to user_id AAD,
//     transparent needs-rehash detection (parameter upgrades and DEK rotation),
//     constant-time comparison, dummy-hash latency equalization on unknown
//     email lookups, and a bounded in-process concurrency semaphore preventing
//     OOM during credential-stuffing bursts.
//   - [UserErasureKeyManager]: Per-user 256-bit PII DEK provisioning wrapped
//     with USER_ADMIN_KEK_FILE via Go 1.27 hybrid hpke.MLKEM1024P384(),
//     per-column HKDF-SHA-384 subkeys over the closed ADR-0025 direct-PII
//     column allow-list, explicit [UserErasureKeyManager.SealUserPII] /
//     [UserErasureKeyManager.OpenUserPII] helpers bound to
//     (schema, table, column, row_id, user_id) AAD, and irreversible Art. 17
//     crypto-shredding returning [ErrUserKeyShredded].
//   - [JWTManager]: Short-lived (1m..15m) FIPS 204 ML-DSA-65/ML-DSA-87 access
//     JWT signing with optional transitional Ed25519 (EdDSA) kid coexistence,
//     strictly non-PII claims (sub, role, sid, mfa, mfa_at, scope including
//     PRIVACY_ONLY, jti, iss, aud, iat, exp) with kid in the JOSE protected
//     header, overlapping kid key rotation, and GetJwks JSON Web Key
//     publication.
//   - Opaque tokens ([GenerateOpaqueToken], [HashOpaqueToken],
//     [VerifyOpaqueToken]) and [BlindIndexer]: >= 256-bit crypto/rand tokens
//     stored strictly as 48-byte SHA-384 digests, HMAC-SHA-384 blind indexing
//     for users.email_bidx and email_change_tokens.new_email_bidx, and a
//     48-byte CSPRNG replacement helper ([GenerateErasedEmailBlindIndex]) for
//     GDPR Art. 17 email release.
//   - MFA Engine ([TOTPEngine], [WebAuthnEngine], [RecoveryCodeEngine]):
//     RFC 6238 6-digit 30-second TOTP (+/-1 window, last_used_timestep replay
//     prevention), pure-Go WebAuthn/Passkey registration and assertion
//     verification (ES256, ES384, ES512, EdDSA, RS256) with monotonic
//     sign_count clone detection and row-bound ppenc1 AEAD encryption of
//     encrypted_secret and public_key_enc, plus single-use HMAC-SHA-384 or
//     Argon2id hashed backup recovery codes.
package crypto
