# `libs/crypto` — Shared Quantum-Safe Cryptography & Encrypted SQLite Library

- **Module Path:** `github.com/ladrost/princesspink/libs/crypto`
- **Module Version:** [`VERSION`](VERSION) (`0.1.5`, Go module tag format `libs/crypto/v<VERSION>`)
- **Changelog:** [`CHANGELOG.md`](CHANGELOG.md)
- **Go Baseline:** Go 1.27.5+ (standalone Go module verified with `GOWORK=off` in CI; optional local gitignored `go.work`; Linux-only static `CGO_ENABLED=0` per [`ADR-0011`](../../docs/architecture/ADR-0011-go-as-sole-programming-language.md) & [`ADR-0023`](../../docs/architecture/ADR-0023-linux-binaries-only-for-dev-test-and-prod.md))
- **License:** [BSD-3-Clause](LICENSE)
- **Governing Specifications:** [`docs/Concept.md`](../../docs/Concept.md), [`docs/domain/data-models.md`](../../docs/domain/data-models.md), [`ADR-0014`](../../docs/architecture/ADR-0014-compulsory-go-and-open-source-source-code-documentation.md), [`ADR-0024`](../../docs/architecture/ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md)

---

## Purpose & Bounded Responsibility

`libs/crypto` is PrincessPink's pure-Go (`CGO_ENABLED=0`) quantum-safe cryptographic foundation shared across all stateful microservices. It contains **zero domain logic** and provides uniform, audited primitives targeting ≥ 128-bit post-quantum security (CNSA 2.0 / NIST FIPS 203 & FIPS 204):

1. **`ppenc1` AEAD Column & Field Encryption (`package crypto`):**
   - `KeyRing` manages multi-version 256-bit DEK rings (`KeyStatusActive`, `KeyStatusDecryptOnly`, `KeyStatusRetired`) matching PostgreSQL `<schema>.encryption_keys`.
   - `KeyRing.Seal` / `KeyRing.Open` support `AlgAES256GCM` (`AES_256_GCM`) and `AlgXChaCha20Poly1305` (`XCHACHA20_POLY1305`), purpose-separated `HKDF-SHA-384` subkeys (`crypto/hkdf`), per-operation CSPRNG nonces, and mandatory canonical structured `AAD` (`ColumnAAD`, `ScopedColumnAAD`, `JSONFieldAAD`, `SQLiteCellAAD`).
   - Any row, column, table, schema, sub-scope, or JSON pointer swap fails authentication immediately with `ErrCiphertextTampered`.
   - `SealJSONField`, `OpenJSONField`, `SealJSONDocument`, and `OpenJSONDocument` encrypt Tier 3 PostgreSQL `JSONB` fields into `{"_ppenc": "<base64url(ppenc1)>"}` sentinel objects while preserving non-sensitive structural keys for `CHECK` constraints and queries.
2. **Searchable Exact-Match Blind Indexing & Opaque Tokens (`package crypto`):**
   - `BlindIndex` and `BlindIndexRing` compute deterministic 48-byte `HMAC-SHA-384` blind indexes over canonically normalized plaintext (`NormalizeEmail`, `NormalizeText`, `NormalizeNone`) using independent blind-index master keys (`>= 48` bytes) and `bidx_key_version` rotation (`ComputeAllActiveAndLegacy`).
   - `GenerateOpaqueToken`, `HashOpaqueToken`, `HashOpaqueTokenString`, `VerifyOpaqueToken`, `VerifyOpaqueTokenString`, `SHA384Digest`, `SHA384Hex`, `SHA384ReaderHex`, `HMACSHA384`, and `EqualDigest` support ≥ 256-bit `crypto/rand` security tokens and `SHA-384` / `HMAC-SHA-384` digests.
3. **Post-Quantum Hybrid KEK Wrapping (`crypto/hpke` + `crypto/mlkem`) & FIPS 204 `ML-DSA` Signing (`crypto/mldsa`):**
   - `WrapDEK` / `UnwrapDEK` (and `WrapKey` / `UnwrapKey`) protect schema DEKs and SQLite artifact DEKs via Go 1.27 stdlib `hpke.MLKEM1024P384()` + `hpke.HKDFSHA384()` + `hpke.AES256GCM()` with authenticated context AAD, supporting `GenerateKEKPair`, `DeriveKEKPair`, `DeriveKEKFromHex` (matching `deploy/local/init-secrets.sh` 64-byte hex KEKs), and explicit `crypto/mlkem` + P-384 assembly (`NewKEKPrivateKeyFromComponents`).
   - `MLDSASigner`, `MLDSAVerifier`, and `MLDSAVerifierSet` deliver FIPS 204 `SigAlgMLDSA65` (`ML-DSA-65`) and `SigAlgMLDSA87` (`ML-DSA-87`) signing, PKCS#8 / PKIX PEM serialization (`crypto/x509`), compact JWS signing/verification with overlapping `kid` rotation (`SignJWS` / `VerifyJWS`), and read-only scientific SQLite dataset manifest verification (`SQLiteDatasetManifest`, `SignManifest`, `VerifyManifest`, `VerifyManifestAndContent`).
4. **Chunked Authenticated Blob Streams (`ppenc-stream1`, `package crypto`):**
   - `SealStream` / `OpenStream` (and `SealStreamBytes` / `OpenStreamBytes`) seal arbitrarily large Azure Blob artifacts (per-female Egg-Reserve and per-ejaculation SQLite files) into authenticated 64 KiB AEAD chunks with per-stream HKDF-SHA-384 salts, per-chunk nonces, and chunk-index + final-chunk-flag AAD preventing reordering, duplication, splicing, truncation, or trailing bytes.
5. **Pure-Go Encrypting SQLite VFS (`package sqlitevfs`, `github.com/ladrost/princesspink/libs/crypto/sqlitevfs`):**
   - Registers a pure-Go custom SQLite VFS via `modernc.org/sqlite/vfs.Register` confined strictly inside the caller's root directory using Go's `os.Root`.
   - Encrypts every 4 KiB main database page in place using `AES-256-GCM` with per-page `HKDF-SHA-384` subkeys, page-index AAD, and random 12-byte nonces + 16-byte tags stored in SQLite's native 28-byte reserved page trailer (`ReserveBytes = 28`), and encrypts `-wal`, `-journal`, and `-mj*` auxiliary files in authenticated 4 KiB blocks so **zero plaintext SQLite or WAL bytes ever hit disk** while keeping binaries 100% `CGO_ENABLED=0`.
   - Provides `Registration.OpenDB` (configuring `PRAGMA locking_mode=EXCLUSIVE; PRAGMA journal_mode=WAL; PRAGMA busy_timeout=5000;` and verifying `page_size`) and `Registration.CheckpointAndClose` (`PRAGMA wal_checkpoint(TRUNCATE);`) for Eco Modus `SIGTERM` drains (`ADR-0018`).

---

## Owned Schemas, Interfaces & Configuration

- **PostgreSQL Schemas / SQLite Artifacts Owned:** None (pure shared platform library). Provides the cryptographic wire formats (`ppenc1`, `PPKW`, `ppenc-stream1`) and SQLite VFS layer consumed by microservices owning `<schema>.encryption_keys`, `*_enc` / `*_bidx` columns, and gamete `.sqlite.enc` artifacts.
- **Network / RPC / WebSocket / NATS Interfaces:** None (in-process Go library only).
- **Configuration (`libs/config`) Keys:** None directly; microservices load their isolated per-bounded-context KEKs and key material via `libs/config` (`<SCHEMA>_KEK_FILE`, `SQLITE_GAMETES_KEK_FILE`, `JWT_SIGNING_KEY_FILE`, `STATS_HMAC_PEPPER_FILE`).

---

## Security & Secret-Hygiene Rules

- Never share Root KEKs or DEKs across bounded contexts (`ADR-0024` §3.1).
- Never reuse an AEAD encryption DEK for blind indexing; always maintain a separate `>= 48`-byte blind-index master key (`BlindIndexRing`).
- Always pass exact row/column/path coordinates in `AAD` (`ColumnAAD`, `ScopedColumnAAD`, `JSONFieldAAD`, `SQLiteCellAAD`).
- Call `ZeroBytes` / `KeyRing.Zeroize` / `BlindIndexRing.Zeroize` / `Registration.Close` during graceful shutdown to clear in-memory key material.
- `KeyEntry`, `BlindIndexKeyEntry`, `KEKPrivateKey`, and `MLDSASigner` implement `fmt.Stringer`, `fmt.GoStringer`, and `log/slog.LogValuer` emitting `[REDACTED]` for all secret material.

---

## Local Verification Commands

Run all quality gates from the repository root (`GOOS=linux` enforced by root `Makefile`):

```bash
# Full CI quality gate for libs/crypto (fmt-check, goimports-check, vet, lint, gosec, test-race, vuln)
GOWORK=off make check MODULE=libs/crypto

# Render package documentation and verified executable examples
GOWORK=off make doc MODULE=libs/crypto

# Run race-enabled unit and example tests
GOWORK=off make test-race MODULE=libs/crypto

# Verify SemVer discovery and VERSION hygiene
make versions

# Run JetBrains Qodana Go static analysis (when qodana CLI is installed)
make qodana MODULE=libs/crypto
```
