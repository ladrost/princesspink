// SPDX-License-Identifier: BSD-3-Clause

// Package uuid implements PrincessPink's RFC 9562 UUIDv7 identifier standard
// wrapping github.com/google/uuid (ADR-0007, ADR-0001).
//
// All domain entities, events, transactional outbox records, audit logs, and
// correlation identifiers across PrincessPink microservices use time-ordered
// RFC 9562 UUIDv7 values generated through this package so Go-generated IDs
// match PostgreSQL 18+ native uuidv7() columns, preserve B-tree index locality,
// and support cursor-based pagination.
//
// # Generation and Strict Validation
//
// Call [New] or [NewV7] to generate a monotonically ordered RFC 9562 UUIDv7.
// Reserve [MustNew], [MustParse], and [MustParseNonNil] strictly for package
// initialization and tests.
//
// Validate all external identifiers at HTTP, gRPC, WebSocket, and NATS
// boundaries with [ParseNonNil] (or the typed domain parsers such as
// [ParseCharacterID] and [ParseUserID]). Unlike raw github.com/google/uuid
// parsing, [Parse] and [ParseNonNil] accept strictly the canonical 36-character
// RFC 9562 hyphenated representation (8-4-4-4-12 ASCII hex, case-insensitive on
// input, canonical lowercase on output) and reject non-standard forms such as
// 32-character hex, URN prefixes, or bracketed strings. [ParseNonNil]
// additionally rejects the all-zero nil UUID (00000000-0000-0000-0000-000000000000)
// with [ErrNilUUID].
//
// # Typed Domain Identifiers and Persistence Adapters
//
// Lightweight value types—[CharacterID], [UserID], [GroupID], [WorldServerID],
// and [CorrelationID]—prevent accidentally swapping unrelated entity IDs across
// function and service boundaries while staying trivially convertible to
// string (for Protobuf common.v1.Uuid messages), [16]byte, and pgtype.UUID.
//
// [UUID] and every typed domain identifier implement database/sql
// (driver.Valuer and sql.Scanner), pgx/v5 (pgtype.UUIDValuer and
// pgtype.UUIDScanner), encoding/json, encoding.TextMarshaler,
// encoding.TextUnmarshaler, encoding.BinaryMarshaler,
// encoding.BinaryUnmarshaler, explicit SQLite TEXT/BLOB conversions, and
// log/slog.LogValuer (always emitting the canonical lowercase 36-character
// string). All persistence and wire adapters reject the nil UUID with
// [ErrNilUUID] to prevent accidental nil-UUID persistence. Use [NullUUID] (or
// pointer fields) when a database column or JSON field is intentionally
// nullable.
//
// # Safe SQLite Artifact Filenames
//
// Construct per-female Egg-Reserve and per-ejaculation sperm-cohort SQLite
// filenames strictly through [EggReserveFilename] and [EjaculationFilename]
// (and parse existing artifact names with [ParseEggReserveFilename] and
// [ParseEjaculationFilename]). Both builders validate non-nil RFC 9562 input
// and emit canonical lowercase filenames (egg_reserve_<uuid>.sqlite and
// ejaculation_<uuid>.sqlite), guaranteeing that path separators, parent
// directory segments, NUL bytes, or untrusted characters can never enter
// filesystem paths or Azure Blob Storage keys.
//
// # Deterministic Test Helpers
//
// Fixed-seed unit and simulation cohort tests (make test-sim) can derive
// reproducible RFC 9562 UUIDv7 values with [Deterministic] or monotonic
// deterministic sequences with [NewDeterministicGenerator]. Never use
// deterministic helpers for production entity allocation.
//
// # Security Boundary
//
// RFC 9562 UUIDv7 encodes a 48-bit millisecond creation timestamp in its most
// significant bits and is NOT a cryptographic bearer secret. Never use [UUID],
// [NewV7], or any function in this package for session IDs, refresh tokens,
// CSRF tokens, password-reset codes, email-verification tokens, or unguessable
// invite secrets. Generate all security secrets strictly with crypto/rand
// containing at least 256 bits of entropy (ADR-0007, ADR-0010).
//
// See [RFC 9562], [ADR-0007], and [ADR-0014] for full specifications.
//
// [RFC 9562]: https://www.rfc-editor.org/rfc/rfc9562
// [ADR-0007]: https://github.com/ladrost/princesspink/blob/main/docs/architecture/ADR-0007-shared-uuid-utilities.md
// [ADR-0014]: https://github.com/ladrost/princesspink/blob/main/docs/architecture/ADR-0014-compulsory-go-and-open-source-source-code-documentation.md
package uuid
