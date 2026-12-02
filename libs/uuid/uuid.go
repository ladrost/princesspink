// SPDX-License-Identifier: BSD-3-Clause

package uuid

import (
	"bytes"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	guuid "github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

const (
	// Canonical RFC 9562 hyphenated UUID string length (8-4-4-4-12).
	canonicalStringLen = 36

	// Fixed 128-bit binary UUID representation length in bytes.
	binaryByteLen = 16

	// RFC 9562 version nibble for Unix-epoch time-ordered UUIDv7.
	version7 = 7

	// Bitmask and expected pattern for the RFC 9562 variant field (10xx xxxx).
	rfc9562VariantMask = 0xc0
	rfc9562VariantBits = 0x80
)

var (
	// Nil is the all-zero RFC 9562 nil UUID (00000000-0000-0000-0000-000000000000).
	Nil UUID

	// ErrInvalidUUID indicates that an input string, byte slice, JSON payload, or
	// SQL value is not a valid canonical RFC 9562 UUID.
	ErrInvalidUUID = errors.New("invalid uuid")

	// ErrNilUUID indicates that a nil UUID (00000000-0000-0000-0000-000000000000)
	// or SQL NULL / JSON null value was supplied where a non-nil identifier is required.
	ErrNilUUID = errors.New("nil uuid is not allowed")

	// ErrInvalidArtifactFilename indicates that a SQLite artifact filename does
	// not match the canonical egg_reserve_<uuid>.sqlite or ejaculation_<uuid>.sqlite
	// naming rules or contains unsafe path characters.
	ErrInvalidArtifactFilename = errors.New("invalid sqlite artifact filename")
)

// UUID is a 128-bit RFC 9562 identifier standardized on time-ordered UUIDv7
// across PrincessPink (ADR-0007).
//
// The zero value of UUID is [Nil] (00000000-0000-0000-0000-000000000000). UUID
// is an immutable 16-byte comparable value safe for concurrent reads and use as
// a map key. Persistence and wire adapters (database/sql, pgx/v5, JSON, text,
// binary, and SQLite helpers) reject [Nil] with [ErrNilUUID] to prevent
// accidental nil-UUID storage; use [NullUUID] or pointer fields for nullable
// columns and optional JSON properties.
//
// Security boundary: UUIDv7 embeds a millisecond creation timestamp and must
// never be used as a session ID, refresh token, CSRF token, or password-reset
// secret. Use crypto/rand with at least 256 bits of entropy for security tokens.
type UUID struct {
	raw guuid.UUID
}

// New generates a new monotonically ordered RFC 9562 UUIDv7 identifier.
// It is an alias for [NewV7] and is safe for concurrent use.
func New() (UUID, error) {
	return NewV7()
}

// NewV7 generates a new monotonically ordered RFC 9562 UUIDv7 identifier backed
// by github.com/google/uuid's mutex-serialized timestamp and sub-millisecond
// sequence generator. It is safe for concurrent use.
//
// Security boundary: never use NewV7 for session, refresh, reset, or CSRF
// tokens; use crypto/rand (>= 256 bits) instead.
func NewV7() (UUID, error) {
	id, err := guuid.NewV7()
	if err != nil {
		return Nil, fmt.Errorf("generate uuidv7: %w", err)
	}
	return UUID{raw: id}, nil
}

// MustNew generates a new RFC 9562 UUIDv7 identifier and panics if entropy
// generation fails. Use MustNew strictly in tests and static initialization.
func MustNew() UUID {
	id, err := NewV7()
	if err != nil {
		panic(fmt.Sprintf("uuid: MustNew: %v", err))
	}
	return id
}

// Parse strictly decodes a canonical 36-character RFC 9562 hyphenated UUID
// string (xxxxxxxx-xxxx-xxxx-xxxx-xxxxxxxxxxxx, case-insensitive ASCII hex).
//
// Unlike raw github.com/google/uuid.Parse, Parse rejects 32-character
// unhyphenated strings, URN prefixes, bracketed encodings, whitespace, and any
// extra characters. Parse accepts [Nil] (00000000-0000-0000-0000-000000000000);
// use [ParseNonNil] at API, event, and persistence boundaries to reject nil IDs.
func Parse(s string) (UUID, error) {
	if err := validateCanonicalLayout(s); err != nil {
		return Nil, err
	}
	id, err := guuid.Parse(s)
	if err != nil {
		return Nil, fmt.Errorf("%w: %w", ErrInvalidUUID, err)
	}
	return UUID{raw: id}, nil
}

// ParseNonNil strictly decodes a canonical 36-character RFC 9562 hyphenated
// UUID string and rejects both malformed inputs ([ErrInvalidUUID]) and the nil
// UUID 00000000-0000-0000-0000-000000000000 ([ErrNilUUID]).
func ParseNonNil(s string) (UUID, error) {
	id, err := Parse(s)
	if err != nil {
		return Nil, err
	}
	if id.IsNil() {
		return Nil, ErrNilUUID
	}
	return id, nil
}

// MustParse decodes a canonical 36-character RFC 9562 UUID string via [Parse]
// and panics if parsing fails. Reserve MustParse for tests and initialization.
func MustParse(s string) UUID {
	id, err := Parse(s)
	if err != nil {
		panic(fmt.Sprintf("uuid: MustParse: %v", err))
	}
	return id
}

// MustParseNonNil decodes a canonical non-nil 36-character RFC 9562 UUID string
// via [ParseNonNil] and panics if parsing fails or the UUID is nil. Reserve
// MustParseNonNil for tests and initialization.
func MustParseNonNil(s string) UUID {
	id, err := ParseNonNil(s)
	if err != nil {
		panic(fmt.Sprintf("uuid: MustParseNonNil: %v", err))
	}
	return id
}

// FromBytes decodes a 16-byte big-endian RFC 9562 byte slice into a [UUID].
// It returns [ErrInvalidUUID] if len(b) != 16. FromBytes permits all-zero bytes
// ([Nil]); use [FromBytesNonNil] or [FromSQLiteBlob] when nil must be rejected.
func FromBytes(b []byte) (UUID, error) {
	if len(b) != binaryByteLen {
		return Nil, fmt.Errorf("%w: binary length %d, expected %d", ErrInvalidUUID, len(b), binaryByteLen)
	}
	id, err := guuid.FromBytes(b)
	if err != nil {
		return Nil, fmt.Errorf("%w: %w", ErrInvalidUUID, err)
	}
	return UUID{raw: id}, nil
}

// FromBytesNonNil decodes a 16-byte big-endian RFC 9562 byte slice into a
// non-nil [UUID], returning [ErrInvalidUUID] on wrong length and [ErrNilUUID]
// when all 16 bytes are zero.
func FromBytesNonNil(b []byte) (UUID, error) {
	id, err := FromBytes(b)
	if err != nil {
		return Nil, err
	}
	if id.IsNil() {
		return Nil, ErrNilUUID
	}
	return id, nil
}

// FromPgUUID converts a valid, non-nil pgx/v5 [pgtype.UUID] into a [UUID].
// It returns [ErrNilUUID] when v.Valid is false or v.Bytes is all zeros.
func FromPgUUID(v pgtype.UUID) (UUID, error) {
	if !v.Valid {
		return Nil, ErrNilUUID
	}
	id := UUID{raw: guuid.UUID(v.Bytes)}
	if id.IsNil() {
		return Nil, ErrNilUUID
	}
	return id, nil
}

// FromSQLiteText parses a canonical non-nil 36-character UUID read from a
// SQLite TEXT column, returning [ErrInvalidUUID] or [ErrNilUUID] on invalid data.
func FromSQLiteText(s string) (UUID, error) {
	return ParseNonNil(s)
}

// FromSQLiteBlob decodes a 16-byte big-endian non-nil UUID read from a SQLite
// BLOB column, returning [ErrInvalidUUID] on wrong length or [ErrNilUUID] on
// all-zero bytes.
func FromSQLiteBlob(b []byte) (UUID, error) {
	return FromBytesNonNil(b)
}

// String returns the canonical lowercase 36-character hyphenated RFC 9562
// representation (for example, "0193a8b2-c4d5-7e6f-8a9b-0c1d2e3f4a5b").
// This representation is safe for Protobuf common.v1.Uuid strings, HTTP routes,
// NATS subjects, and structured logs.
func (u UUID) String() string {
	return u.raw.String()
}

// Bytes returns a copy of the 16-byte big-endian RFC 9562 representation.
func (u UUID) Bytes() [16]byte {
	return [16]byte(u.raw)
}

// IsNil reports whether u is the all-zero [Nil] UUID.
func (u UUID) IsNil() bool {
	return u == Nil
}

// IsZero reports whether u is the zero value ([Nil]), enabling Go's
// encoding/json omitzero struct tag.
func (u UUID) IsZero() bool {
	return u.IsNil()
}

// Validate returns [ErrNilUUID] if u is [Nil], and nil otherwise.
func (u UUID) Validate() error {
	if u.IsNil() {
		return ErrNilUUID
	}
	return nil
}

// Version returns the 4-bit RFC 9562 version nibble stored in byte 6 (for
// example, 7 for UUIDv7 and 0 for [Nil]).
func (u UUID) Version() byte {
	return u.raw[6] >> 4
}

// IsV7 reports whether u is a non-nil RFC 9562 version 7 UUID carrying the
// standard RFC 9562 variant bits (10xx xxxx in byte 8).
func (u UUID) IsV7() bool {
	return !u.IsNil() && u.Version() == version7 && (u.raw[8]&rfc9562VariantMask) == rfc9562VariantBits
}

// Time extracts the 48-bit Unix millisecond UTC timestamp encoded in a UUIDv7.
// It returns (time.Time{}, false) when u is not a valid RFC 9562 UUIDv7.
func (u UUID) Time() (time.Time, bool) {
	if !u.IsV7() {
		return time.Time{}, false
	}
	// 48-bit unsigned milliseconds always fit safely in non-negative int64.
	ms := int64(u.raw[0])<<40 |
		int64(u.raw[1])<<32 |
		int64(u.raw[2])<<24 |
		int64(u.raw[3])<<16 |
		int64(u.raw[4])<<8 |
		int64(u.raw[5])
	return time.UnixMilli(ms).UTC(), true
}

// Compare returns an integer comparing u and other in canonical unsigned
// big-endian byte order (-1 if u < other, 0 if u == other, +1 if u > other).
// For RFC 9562 UUIDv7 values, byte order matches chronological timestamp and
// canonical lowercase string order, and supports deadlock-free SQL row locking.
func (u UUID) Compare(other UUID) int {
	return bytes.Compare(u.raw[:], other.raw[:])
}

// LogValue implements [slog.LogValuer], emitting the canonical lowercase
// 36-character UUID string without exposing non-canonical formatting.
func (u UUID) LogValue() slog.Value {
	return slog.StringValue(u.String())
}

// PgUUID converts u to a pgx/v5 [pgtype.UUID]. When u is [Nil], the returned
// pgtype.UUID has Valid == false.
func (u UUID) PgUUID() pgtype.UUID {
	if u.IsNil() {
		return pgtype.UUID{}
	}
	return pgtype.UUID{Bytes: u.Bytes(), Valid: true}
}

// UUIDValue implements [pgtype.UUIDValuer] for native pgx/v5 encoding. It
// returns [ErrNilUUID] when u is [Nil] to prevent accidental nil-UUID storage.
func (u UUID) UUIDValue() (pgtype.UUID, error) {
	if u.IsNil() {
		return pgtype.UUID{}, ErrNilUUID
	}
	return pgtype.UUID{Bytes: u.Bytes(), Valid: true}, nil
}

// ScanUUID implements [pgtype.UUIDScanner] for native pgx/v5 decoding. It
// returns [ErrNilUUID] on SQL NULL (v.Valid == false) or an all-zero UUID and
// leaves u unchanged on error.
func (u *UUID) ScanUUID(v pgtype.UUID) error {
	if u == nil {
		return fmt.Errorf("%w: nil destination pointer", ErrInvalidUUID)
	}
	parsed, err := FromPgUUID(v)
	if err != nil {
		return err
	}
	*u = parsed
	return nil
}

// Value implements [driver.Valuer] for database/sql persistence, returning the
// canonical lowercase 36-character string (compatible with PostgreSQL uuid and
// SQLite TEXT columns). It returns [ErrNilUUID] when u is [Nil].
func (u UUID) Value() (driver.Value, error) {
	if u.IsNil() {
		return nil, ErrNilUUID
	}
	return u.String(), nil
}

// Scan implements database/sql.Scanner, accepting canonical 36-character
// strings, 36-byte UTF-8 TEXT slices, 16-byte SQLite BLOB slices, and [16]byte
// arrays. It rejects SQL NULL, [Nil], and malformed representations while
// leaving u unchanged on error.
func (u *UUID) Scan(src any) error {
	if u == nil {
		return fmt.Errorf("%w: nil destination pointer", ErrInvalidUUID)
	}
	parsed, err := scanNonNil(src)
	if err != nil {
		return err
	}
	*u = parsed
	return nil
}

// SQLiteText returns the canonical lowercase 36-character string for SQLite
// TEXT column binding, returning [ErrNilUUID] if u is [Nil].
func (u UUID) SQLiteText() (string, error) {
	if u.IsNil() {
		return "", ErrNilUUID
	}
	return u.String(), nil
}

// SQLiteBlob returns a fresh 16-byte big-endian slice for compact SQLite BLOB
// column binding, returning [ErrNilUUID] if u is [Nil].
func (u UUID) SQLiteBlob() ([]byte, error) {
	if u.IsNil() {
		return nil, ErrNilUUID
	}
	out := make([]byte, binaryByteLen)
	copy(out, u.raw[:])
	return out, nil
}

// MarshalText implements encoding.TextMarshaler, encoding u as its canonical
// lowercase 36-character UTF-8 representation. It returns [ErrNilUUID] if u is
// [Nil].
func (u UUID) MarshalText() ([]byte, error) {
	if u.IsNil() {
		return nil, ErrNilUUID
	}
	return []byte(u.String()), nil
}

// UnmarshalText implements encoding.TextUnmarshaler, strictly decoding a
// canonical non-nil 36-character UUID. It leaves u unchanged on error.
func (u *UUID) UnmarshalText(text []byte) error {
	if u == nil {
		return fmt.Errorf("%w: nil destination pointer", ErrInvalidUUID)
	}
	parsed, err := ParseNonNil(string(text))
	if err != nil {
		return err
	}
	*u = parsed
	return nil
}

// MarshalJSON implements json.Marshaler, encoding u as a JSON string containing
// its canonical lowercase 36-character representation. It returns [ErrNilUUID]
// if u is [Nil].
func (u UUID) MarshalJSON() ([]byte, error) {
	if u.IsNil() {
		return nil, ErrNilUUID
	}
	buf := make([]byte, 0, canonicalStringLen+2)
	buf = append(buf, '"')
	buf = append(buf, u.String()...)
	buf = append(buf, '"')
	return buf, nil
}

// UnmarshalJSON implements json.Unmarshaler, decoding a JSON string into a
// non-nil [UUID]. It rejects JSON null ([ErrNilUUID]), non-string JSON values
// ([ErrInvalidUUID]), malformed strings, and the nil UUID while leaving u
// unchanged on error.
func (u *UUID) UnmarshalJSON(data []byte) error {
	if u == nil {
		return fmt.Errorf("%w: nil destination pointer", ErrInvalidUUID)
	}
	trimmed := bytes.TrimSpace(data)
	if bytes.Equal(trimmed, []byte("null")) {
		return ErrNilUUID
	}
	var raw string
	if err := json.Unmarshal(trimmed, &raw); err != nil {
		return fmt.Errorf("%w: json string required: %w", ErrInvalidUUID, err)
	}
	parsed, err := ParseNonNil(raw)
	if err != nil {
		return err
	}
	*u = parsed
	return nil
}

// MarshalBinary implements encoding.BinaryMarshaler, returning a fresh 16-byte
// big-endian copy of u. It returns [ErrNilUUID] if u is [Nil].
func (u UUID) MarshalBinary() ([]byte, error) {
	return u.SQLiteBlob()
}

// UnmarshalBinary implements encoding.BinaryUnmarshaler, decoding a 16-byte
// big-endian non-nil UUID. It leaves u unchanged on error.
func (u *UUID) UnmarshalBinary(data []byte) error {
	if u == nil {
		return fmt.Errorf("%w: nil destination pointer", ErrInvalidUUID)
	}
	parsed, err := FromBytesNonNil(data)
	if err != nil {
		return err
	}
	*u = parsed
	return nil
}

// NullUUID represents an optional [UUID] that may be SQL NULL or JSON null
// (such as mother_uuid for parentless founder characters or group_id for
// standalone off-group simulations).
//
// When Valid is true, UUID must be non-nil; persistence and marshaling methods
// reject Valid == true paired with [Nil] using [ErrNilUUID].
type NullUUID struct {
	// UUID holds the canonical non-nil identifier when Valid is true.
	UUID UUID
	// Valid reports whether UUID is present (non-NULL).
	Valid bool
}

// NullUUIDFrom constructs a valid [NullUUID] from a non-nil [UUID]. It returns
// [ErrNilUUID] if id is [Nil].
func NullUUIDFrom(id UUID) (NullUUID, error) {
	if id.IsNil() {
		return NullUUID{}, ErrNilUUID
	}
	return NullUUID{UUID: id, Valid: true}, nil
}

// NullUUIDFromPtr converts an optional [UUID] pointer into a [NullUUID]. A nil
// pointer yields an invalid (SQL NULL / JSON null) NullUUID with a nil error;
// a non-nil pointer holding [Nil] returns [ErrNilUUID].
func NullUUIDFromPtr(id *UUID) (NullUUID, error) {
	if id == nil {
		return NullUUID{}, nil
	}
	return NullUUIDFrom(*id)
}

// String returns the canonical lowercase 36-character UUID when Valid is true,
// or the empty string when Valid is false.
func (n NullUUID) String() string {
	if !n.Valid {
		return ""
	}
	return n.UUID.String()
}

// IsZero reports whether n represents SQL NULL / JSON null (Valid == false),
// enabling Go's encoding/json omitzero struct tag.
func (n NullUUID) IsZero() bool {
	return !n.Valid
}

// LogValue implements [slog.LogValuer], emitting the canonical lowercase UUID
// string when Valid is true or a nil slog value when Valid is false.
func (n NullUUID) LogValue() slog.Value {
	if !n.Valid {
		return slog.AnyValue(nil)
	}
	return n.UUID.LogValue()
}

// PgUUID converts n to a pgx/v5 [pgtype.UUID]. If Valid is false or UUID is
// [Nil], the returned pgtype.UUID has Valid == false.
func (n NullUUID) PgUUID() pgtype.UUID {
	if !n.Valid || n.UUID.IsNil() {
		return pgtype.UUID{}
	}
	return pgtype.UUID{Bytes: n.UUID.Bytes(), Valid: true}
}

// UUIDValue implements [pgtype.UUIDValuer] for pgx/v5 encoding. An invalid
// NullUUID encodes as SQL NULL; a valid NullUUID with [Nil] returns [ErrNilUUID].
func (n NullUUID) UUIDValue() (pgtype.UUID, error) {
	if !n.Valid {
		return pgtype.UUID{}, nil
	}
	return n.UUID.UUIDValue()
}

// ScanUUID implements [pgtype.UUIDScanner] for pgx/v5 decoding. SQL NULL
// (v.Valid == false) sets n to invalid; a valid all-zero UUID returns
// [ErrNilUUID] and leaves n unchanged.
func (n *NullUUID) ScanUUID(v pgtype.UUID) error {
	if n == nil {
		return fmt.Errorf("%w: nil destination pointer", ErrInvalidUUID)
	}
	if !v.Valid {
		*n = NullUUID{}
		return nil
	}
	parsed, err := FromPgUUID(v)
	if err != nil {
		return err
	}
	*n = NullUUID{UUID: parsed, Valid: true}
	return nil
}

// Value implements [driver.Valuer] for database/sql persistence, returning nil
// (SQL NULL) when Valid is false or the canonical lowercase 36-character string
// when Valid is true.
func (n NullUUID) Value() (driver.Value, error) {
	if !n.Valid {
		return nil, nil
	}
	return n.UUID.Value()
}

// Scan implements database/sql.Scanner, mapping SQL NULL to Valid == false and
// decoding SQLite TEXT/BLOB or PostgreSQL UUID values into a non-nil [UUID].
func (n *NullUUID) Scan(src any) error {
	if n == nil {
		return fmt.Errorf("%w: nil destination pointer", ErrInvalidUUID)
	}
	if src == nil {
		*n = NullUUID{}
		return nil
	}
	parsed, err := scanNonNil(src)
	if err != nil {
		return err
	}
	*n = NullUUID{UUID: parsed, Valid: true}
	return nil
}

// MarshalText implements encoding.TextMarshaler, encoding an invalid NullUUID
// as empty text and a valid NullUUID as its canonical lowercase UUID.
func (n NullUUID) MarshalText() ([]byte, error) {
	if !n.Valid {
		return []byte{}, nil
	}
	return n.UUID.MarshalText()
}

// UnmarshalText implements encoding.TextUnmarshaler, mapping empty text to
// Valid == false and non-empty text to a strictly validated non-nil [UUID].
func (n *NullUUID) UnmarshalText(text []byte) error {
	if n == nil {
		return fmt.Errorf("%w: nil destination pointer", ErrInvalidUUID)
	}
	if len(text) == 0 {
		*n = NullUUID{}
		return nil
	}
	parsed, err := ParseNonNil(string(text))
	if err != nil {
		return err
	}
	*n = NullUUID{UUID: parsed, Valid: true}
	return nil
}

// MarshalJSON implements json.Marshaler, encoding an invalid NullUUID as JSON
// null and a valid NullUUID as a canonical lowercase UUID JSON string.
func (n NullUUID) MarshalJSON() ([]byte, error) {
	if !n.Valid {
		return []byte("null"), nil
	}
	return n.UUID.MarshalJSON()
}

// UnmarshalJSON implements json.Unmarshaler, mapping JSON null to Valid == false
// and a JSON string to a strictly validated non-nil [UUID].
func (n *NullUUID) UnmarshalJSON(data []byte) error {
	if n == nil {
		return fmt.Errorf("%w: nil destination pointer", ErrInvalidUUID)
	}
	trimmed := bytes.TrimSpace(data)
	if bytes.Equal(trimmed, []byte("null")) {
		*n = NullUUID{}
		return nil
	}
	var parsed UUID
	if err := parsed.UnmarshalJSON(trimmed); err != nil {
		return err
	}
	*n = NullUUID{UUID: parsed, Valid: true}
	return nil
}

// Enforces the exact 36-character RFC 9562 hyphenated form before delegating
// to github.com/google/uuid, which otherwise accepts non-standard URN,
// unhyphenated, and unvalidated 38-byte bracketed inputs.
func validateCanonicalLayout(s string) error {
	if len(s) != canonicalStringLen {
		return fmt.Errorf("%w: length %d, expected %d", ErrInvalidUUID, len(s), canonicalStringLen)
	}
	if s[8] != '-' || s[13] != '-' || s[18] != '-' || s[23] != '-' {
		return fmt.Errorf("%w: expected canonical 8-4-4-4-12 hyphen layout", ErrInvalidUUID)
	}
	for i := range len(s) {
		if i == 8 || i == 13 || i == 18 || i == 23 {
			continue
		}
		if !isASCIIHex(s[i]) {
			return fmt.Errorf("%w: non-hex character at index %d", ErrInvalidUUID, i)
		}
	}
	return nil
}

func isASCIIHex(b byte) bool {
	return (b >= '0' && b <= '9') || (b >= 'a' && b <= 'f') || (b >= 'A' && b <= 'F')
}

func isLowerASCIIHex(b byte) bool {
	return (b >= '0' && b <= '9') || (b >= 'a' && b <= 'f')
}

func scanNonNil(src any) (UUID, error) {
	switch v := src.(type) {
	case nil:
		return Nil, ErrNilUUID
	case string:
		return ParseNonNil(v)
	case []byte:
		switch len(v) {
		case binaryByteLen:
			return FromBytesNonNil(v)
		case canonicalStringLen:
			return ParseNonNil(string(v))
		default:
			return Nil, fmt.Errorf("%w: byte slice length %d, expected %d or %d", ErrInvalidUUID, len(v), binaryByteLen, canonicalStringLen)
		}
	case [16]byte:
		return FromBytesNonNil(v[:])
	default:
		return Nil, fmt.Errorf("%w: unsupported scan type %T", ErrInvalidUUID, src)
	}
}
