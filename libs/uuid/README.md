# `libs/uuid` — Shared RFC 9562 UUIDv7 Utilities

- **Module Path:** `github.com/ladrost/princesspink/libs/uuid`
- **Module Version:** [`VERSION`](VERSION) (`0.1.3`, Go module tag format `libs/uuid/v<VERSION>`)
- **Changelog:** [`CHANGELOG.md`](CHANGELOG.md)
- **Go Baseline:** Go 1.27.5+ (standalone Go module verified with `GOWORK=off` in CI; optional local gitignored `go.work`; Linux-only per [`ADR-0023`](../../docs/architecture/ADR-0023-linux-binaries-only-for-dev-test-and-prod.md))
- **License:** [BSD-3-Clause](LICENSE)
- **Governing Specifications:** [`docs/Concept.md`](../../docs/Concept.md), [`ADR-0001`](../../docs/architecture/ADR-0001-minimum-postgresql-version.md), [`ADR-0007`](../../docs/architecture/ADR-0007-shared-uuid-utilities.md), [`ADR-0014`](../../docs/architecture/ADR-0014-compulsory-go-and-open-source-source-code-documentation.md)

---

## Purpose & Bounded Responsibility

`libs/uuid` implements PrincessPink's **RFC 9562 UUIDv7** identifier standard wrapping `github.com/google/uuid`. All PrincessPink microservices import `libs/uuid` rather than importing `github.com/google/uuid` directly or generating random UUIDv4 values for domain entities.

Key responsibilities:

1. **Monotonic RFC 9562 UUIDv7 Generation:** `New()` / `NewV7()` produce time-ordered, monotonically increasing UUIDv7 identifiers matching PostgreSQL 19+ native `uuidv7()` columns (`ADR-0001`) for optimal B-tree locality and cursor pagination. `MustNew()`, `MustParse()`, and `MustParseNonNil()` are provided strictly for tests and static initialization.
2. **Strict Boundary Validation:** `Parse(string)` and `ParseNonNil(string)` enforce exact canonical 36-character RFC 9562 hyphenated syntax (`xxxxxxxx-xxxx-xxxx-xxxx-xxxxxxxxxxxx`, case-insensitive ASCII hex on input, canonical lowercase on output), rejecting non-standard URN, bracketed, or 32-character encodings. `ParseNonNil` additionally rejects the nil UUID (`00000000-0000-0000-0000-000000000000`) with `ErrNilUUID`.
3. **Typed Domain Identifiers:** Distinct lightweight 16-byte value types—`CharacterID`, `UserID`, `GroupID`, `WorldServerID`, and `CorrelationID`—prevent accidental cross-entity parameter swaps while remaining trivially convertible to `string` (for Protobuf `princesspink.common.v1.Uuid`), `[16]byte`, `pgtype.UUID`, and SQLite `TEXT`/`BLOB`.
4. **Persistence & Wire Interoperability:** `UUID`, `NullUUID`, and every typed domain identifier implement:
   - `database/sql` (`driver.Valuer` and `sql.Scanner`, reading both 36-byte SQLite/SQL `TEXT` and 16-byte SQLite `BLOB`),
   - `pgx/v5` (`pgtype.UUIDValuer` and `pgtype.UUIDScanner`),
   - `encoding/json`, `encoding.TextMarshaler` / `TextUnmarshaler`, and `encoding.BinaryMarshaler` / `BinaryUnmarshaler`,
   - explicit `SQLiteText()` / `SQLiteBlob()` conversions, and
   - `log/slog.LogValuer` (always emitting the canonical lowercase 36-character string).
   All non-nullable types reject the nil UUID (`ErrNilUUID`) on persistence and marshaling to prevent accidental nil-UUID storage. Use `NullUUID` or pointer fields for nullable database columns and JSON properties.
5. **Path-Traversal-Safe SQLite Artifact Filenames:** `EggReserveFilename(characterID)` (`egg_reserve_<uuid>.sqlite`) and `EjaculationFilename(eventID)` (`ejaculation_<uuid>.sqlite`), paired with `ParseEggReserveFilename` and `ParseEjaculationFilename`, guarantee that only validated canonical lowercase RFC 9562 UUIDs ever enter local SQLite filenames or Azure Blob Storage keys.
6. **Deterministic Test Helpers:** `Deterministic(seed)` and `NewDeterministicGenerator(seed)` derive reproducible, strictly valid RFC 9562 UUIDv7 values and monotonic sequences via domain-separated SHA-256 for fixed-seed simulation cohort tests (`make test-sim`).

---

## Security Boundary (Non-Negotiable)

> **NEVER use UUIDv7 or any function in `libs/uuid` for security secrets.**

RFC 9562 UUIDv7 embeds a 48-bit millisecond Unix creation timestamp in its leading bits and is designed strictly for non-secret entity, event, outbox, audit, and correlation identifiers. For **session IDs, refresh tokens, CSRF tokens, password-reset codes, email-verification tokens, and unguessable invite secrets**, generate random bytes strictly with `crypto/rand` containing **at least 256 bits (32 bytes) of entropy** and persist only their **SHA-384** hashes ([`ADR-0007`](../../docs/architecture/ADR-0007-shared-uuid-utilities.md), [`ADR-0010`](../../docs/architecture/ADR-0010-user-admin-auth-rbac-and-group-management.md), [`ADR-0024`](../../docs/architecture/ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md)).

---

## Owned Schemas, Interfaces & Configuration

- **PostgreSQL Schemas / SQLite Artifacts Owned:** None (pure shared platform library). Provides persistence adapters for PostgreSQL 19+ `uuid` columns and SQLite `TEXT`/`BLOB` columns, plus canonical filename builders for `egg_reserve_<uuid>.sqlite` and `ejaculation_<uuid>.sqlite`.
- **Network / RPC / WebSocket / NATS Interfaces:** None (in-process Go library only).
- **Configuration (`libs/config`) Keys:** None.

---

## Local Verification Commands

Run all quality gates from the repository root (`GOOS=linux` enforced by root `Makefile`):

```bash
# Full CI quality gate for libs/uuid (fmt-check, goimports-check, vet, lint, gosec, test-race, vuln)
make check MODULE=libs/uuid

# Render package documentation and verified executable examples
make doc MODULE=libs/uuid

# Run race-enabled unit and example tests
make test-race MODULE=libs/uuid

# Verify SemVer discovery and VERSION hygiene
make versions

# Run JetBrains Qodana Go static analysis (when qodana CLI is installed)
make qodana MODULE=libs/uuid
```
