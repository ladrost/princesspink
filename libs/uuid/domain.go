// SPDX-License-Identifier: BSD-3-Clause

package uuid

import (
	"database/sql"
	"database/sql/driver"
	"encoding"
	"encoding/json"
	"fmt"
	"log/slog"

	"github.com/jackc/pgx/v5/pgtype"
)

// Compile-time interface compliance assertions for UUID, NullUUID, and every
// typed domain identifier across database/sql, pgx/v5, JSON, text, binary, and slog.
var (
	_ fmt.Stringer               = UUID{}
	_ slog.LogValuer             = UUID{}
	_ driver.Valuer              = UUID{}
	_ sql.Scanner                = (*UUID)(nil)
	_ pgtype.UUIDValuer          = UUID{}
	_ pgtype.UUIDScanner         = (*UUID)(nil)
	_ encoding.TextMarshaler     = UUID{}
	_ encoding.TextUnmarshaler   = (*UUID)(nil)
	_ json.Marshaler             = UUID{}
	_ json.Unmarshaler           = (*UUID)(nil)
	_ encoding.BinaryMarshaler   = UUID{}
	_ encoding.BinaryUnmarshaler = (*UUID)(nil)

	_ fmt.Stringer             = NullUUID{}
	_ slog.LogValuer           = NullUUID{}
	_ driver.Valuer            = NullUUID{}
	_ sql.Scanner              = (*NullUUID)(nil)
	_ pgtype.UUIDValuer        = NullUUID{}
	_ pgtype.UUIDScanner       = (*NullUUID)(nil)
	_ encoding.TextMarshaler   = NullUUID{}
	_ encoding.TextUnmarshaler = (*NullUUID)(nil)
	_ json.Marshaler           = NullUUID{}
	_ json.Unmarshaler         = (*NullUUID)(nil)

	_ fmt.Stringer               = CharacterID{}
	_ slog.LogValuer             = CharacterID{}
	_ driver.Valuer              = CharacterID{}
	_ sql.Scanner                = (*CharacterID)(nil)
	_ pgtype.UUIDValuer          = CharacterID{}
	_ pgtype.UUIDScanner         = (*CharacterID)(nil)
	_ encoding.TextMarshaler     = CharacterID{}
	_ encoding.TextUnmarshaler   = (*CharacterID)(nil)
	_ json.Marshaler             = CharacterID{}
	_ json.Unmarshaler           = (*CharacterID)(nil)
	_ encoding.BinaryMarshaler   = CharacterID{}
	_ encoding.BinaryUnmarshaler = (*CharacterID)(nil)

	_ fmt.Stringer               = UserID{}
	_ slog.LogValuer             = UserID{}
	_ driver.Valuer              = UserID{}
	_ sql.Scanner                = (*UserID)(nil)
	_ pgtype.UUIDValuer          = UserID{}
	_ pgtype.UUIDScanner         = (*UserID)(nil)
	_ encoding.TextMarshaler     = UserID{}
	_ encoding.TextUnmarshaler   = (*UserID)(nil)
	_ json.Marshaler             = UserID{}
	_ json.Unmarshaler           = (*UserID)(nil)
	_ encoding.BinaryMarshaler   = UserID{}
	_ encoding.BinaryUnmarshaler = (*UserID)(nil)

	_ fmt.Stringer               = GroupID{}
	_ slog.LogValuer             = GroupID{}
	_ driver.Valuer              = GroupID{}
	_ sql.Scanner                = (*GroupID)(nil)
	_ pgtype.UUIDValuer          = GroupID{}
	_ pgtype.UUIDScanner         = (*GroupID)(nil)
	_ encoding.TextMarshaler     = GroupID{}
	_ encoding.TextUnmarshaler   = (*GroupID)(nil)
	_ json.Marshaler             = GroupID{}
	_ json.Unmarshaler           = (*GroupID)(nil)
	_ encoding.BinaryMarshaler   = GroupID{}
	_ encoding.BinaryUnmarshaler = (*GroupID)(nil)

	_ fmt.Stringer               = WorldServerID{}
	_ slog.LogValuer             = WorldServerID{}
	_ driver.Valuer              = WorldServerID{}
	_ sql.Scanner                = (*WorldServerID)(nil)
	_ pgtype.UUIDValuer          = WorldServerID{}
	_ pgtype.UUIDScanner         = (*WorldServerID)(nil)
	_ encoding.TextMarshaler     = WorldServerID{}
	_ encoding.TextUnmarshaler   = (*WorldServerID)(nil)
	_ json.Marshaler             = WorldServerID{}
	_ json.Unmarshaler           = (*WorldServerID)(nil)
	_ encoding.BinaryMarshaler   = WorldServerID{}
	_ encoding.BinaryUnmarshaler = (*WorldServerID)(nil)

	_ fmt.Stringer               = CorrelationID{}
	_ slog.LogValuer             = CorrelationID{}
	_ driver.Valuer              = CorrelationID{}
	_ sql.Scanner                = (*CorrelationID)(nil)
	_ pgtype.UUIDValuer          = CorrelationID{}
	_ pgtype.UUIDScanner         = (*CorrelationID)(nil)
	_ encoding.TextMarshaler     = CorrelationID{}
	_ encoding.TextUnmarshaler   = (*CorrelationID)(nil)
	_ json.Marshaler             = CorrelationID{}
	_ json.Unmarshaler           = (*CorrelationID)(nil)
	_ encoding.BinaryMarshaler   = CorrelationID{}
	_ encoding.BinaryUnmarshaler = (*CorrelationID)(nil)
)

// CharacterID is a strongly typed RFC 9562 UUIDv7 identifier for a PrincessPink
// Character entity, assigned permanently at conception or parentless founder
// generation (ADR-0007). Its distinct Go type prevents accidental argument swaps
// with [UserID], [GroupID], [WorldServerID], or [CorrelationID].
type CharacterID struct {
	id UUID
}

// NewCharacterID generates a new monotonically ordered RFC 9562 UUIDv7 wrapped
// as a [CharacterID]. It is safe for concurrent use.
func NewCharacterID() (CharacterID, error) {
	id, err := NewV7()
	if err != nil {
		return CharacterID{}, err
	}
	return CharacterID{id: id}, nil
}

// ParseCharacterID strictly parses a canonical non-nil 36-character RFC 9562
// UUID string into a [CharacterID], returning [ErrInvalidUUID] or [ErrNilUUID]
// on invalid input.
func ParseCharacterID(s string) (CharacterID, error) {
	id, err := ParseNonNil(s)
	if err != nil {
		return CharacterID{}, err
	}
	return CharacterID{id: id}, nil
}

// MustParseCharacterID parses a canonical non-nil 36-character UUID string into
// a [CharacterID] and panics on error. Reserve MustParseCharacterID for tests
// and initialization.
func MustParseCharacterID(s string) CharacterID {
	return CharacterID{id: MustParseNonNil(s)}
}

// CharacterIDFromUUID wraps a non-nil [UUID] as a [CharacterID], returning
// [ErrNilUUID] when id is [Nil].
func CharacterIDFromUUID(id UUID) (CharacterID, error) {
	if err := id.Validate(); err != nil {
		return CharacterID{}, err
	}
	return CharacterID{id: id}, nil
}

// CharacterIDFromBytes decodes a 16-byte big-endian non-nil RFC 9562 byte slice
// (such as a SQLite BLOB) into a [CharacterID].
func CharacterIDFromBytes(b []byte) (CharacterID, error) {
	id, err := FromBytesNonNil(b)
	if err != nil {
		return CharacterID{}, err
	}
	return CharacterID{id: id}, nil
}

// CharacterIDFromPgUUID converts a valid non-nil pgx/v5 [pgtype.UUID] into a
// [CharacterID], returning [ErrNilUUID] on NULL or all-zero bytes.
func CharacterIDFromPgUUID(v pgtype.UUID) (CharacterID, error) {
	id, err := FromPgUUID(v)
	if err != nil {
		return CharacterID{}, err
	}
	return CharacterID{id: id}, nil
}

// UUID returns the underlying [UUID] value.
func (c CharacterID) UUID() UUID { return c.id }

// String returns the canonical lowercase 36-character RFC 9562 UUID string.
func (c CharacterID) String() string { return c.id.String() }

// Bytes returns a copy of the 16-byte big-endian RFC 9562 representation.
func (c CharacterID) Bytes() [16]byte { return c.id.Bytes() }

// IsNil reports whether c is the zero/nil [CharacterID].
func (c CharacterID) IsNil() bool { return c.id.IsNil() }

// IsZero reports whether c is the zero value, enabling Go's encoding/json omitzero tag.
func (c CharacterID) IsZero() bool { return c.id.IsZero() }

// Validate returns [ErrNilUUID] if c is nil, and nil otherwise.
func (c CharacterID) Validate() error { return c.id.Validate() }

// Compare compares c and other in canonical unsigned byte order (-1, 0, +1).
func (c CharacterID) Compare(other CharacterID) int { return c.id.Compare(other.id) }

// LogValue implements [slog.LogValuer], emitting the canonical lowercase 36-character string.
func (c CharacterID) LogValue() slog.Value { return c.id.LogValue() }

// PgUUID converts c to a pgx/v5 [pgtype.UUID].
func (c CharacterID) PgUUID() pgtype.UUID { return c.id.PgUUID() }

// UUIDValue implements [pgtype.UUIDValuer], rejecting a nil [CharacterID] with [ErrNilUUID].
func (c CharacterID) UUIDValue() (pgtype.UUID, error) { return c.id.UUIDValue() }

// ScanUUID implements [pgtype.UUIDScanner], rejecting SQL NULL and nil UUIDs.
func (c *CharacterID) ScanUUID(v pgtype.UUID) error {
	if c == nil {
		return fmt.Errorf("%w: nil destination pointer", ErrInvalidUUID)
	}
	return c.id.ScanUUID(v)
}

// Value implements [driver.Valuer] for database/sql, returning the canonical lowercase string.
func (c CharacterID) Value() (driver.Value, error) { return c.id.Value() }

// Scan implements [sql.Scanner], accepting SQLite TEXT/BLOB and PostgreSQL UUID values.
func (c *CharacterID) Scan(src any) error {
	if c == nil {
		return fmt.Errorf("%w: nil destination pointer", ErrInvalidUUID)
	}
	return c.id.Scan(src)
}

// SQLiteText returns the canonical lowercase 36-character string for SQLite TEXT binding.
func (c CharacterID) SQLiteText() (string, error) { return c.id.SQLiteText() }

// SQLiteBlob returns a fresh 16-byte slice for compact SQLite BLOB binding.
func (c CharacterID) SQLiteBlob() ([]byte, error) { return c.id.SQLiteBlob() }

// MarshalText implements [encoding.TextMarshaler], rejecting nil with [ErrNilUUID].
func (c CharacterID) MarshalText() ([]byte, error) { return c.id.MarshalText() }

// UnmarshalText implements [encoding.TextUnmarshaler], strictly rejecting nil and malformed input.
func (c *CharacterID) UnmarshalText(text []byte) error {
	if c == nil {
		return fmt.Errorf("%w: nil destination pointer", ErrInvalidUUID)
	}
	return c.id.UnmarshalText(text)
}

// MarshalJSON implements [json.Marshaler], rejecting nil with [ErrNilUUID].
func (c CharacterID) MarshalJSON() ([]byte, error) { return c.id.MarshalJSON() }

// UnmarshalJSON implements [json.Unmarshaler], rejecting JSON null, nil UUID, and malformed input.
func (c *CharacterID) UnmarshalJSON(data []byte) error {
	if c == nil {
		return fmt.Errorf("%w: nil destination pointer", ErrInvalidUUID)
	}
	return c.id.UnmarshalJSON(data)
}

// MarshalBinary implements [encoding.BinaryMarshaler], returning 16 big-endian bytes.
func (c CharacterID) MarshalBinary() ([]byte, error) { return c.id.MarshalBinary() }

// UnmarshalBinary implements [encoding.BinaryUnmarshaler], decoding 16 big-endian non-nil bytes.
func (c *CharacterID) UnmarshalBinary(data []byte) error {
	if c == nil {
		return fmt.Errorf("%w: nil destination pointer", ErrInvalidUUID)
	}
	return c.id.UnmarshalBinary(data)
}

// UserID is a strongly typed RFC 9562 UUIDv7 identifier for an authenticated
// PrincessPink user account (ADR-0007, ADR-0010). It carries no PII and is safe
// to emit in structured logs as user_uuid.
type UserID struct {
	id UUID
}

// NewUserID generates a new monotonically ordered RFC 9562 UUIDv7 wrapped as a
// [UserID]. It is safe for concurrent use.
func NewUserID() (UserID, error) {
	id, err := NewV7()
	if err != nil {
		return UserID{}, err
	}
	return UserID{id: id}, nil
}

// ParseUserID strictly parses a canonical non-nil 36-character RFC 9562 UUID
// string into a [UserID], returning [ErrInvalidUUID] or [ErrNilUUID] on error.
func ParseUserID(s string) (UserID, error) {
	id, err := ParseNonNil(s)
	if err != nil {
		return UserID{}, err
	}
	return UserID{id: id}, nil
}

// MustParseUserID parses a canonical non-nil 36-character UUID string into a
// [UserID] and panics on error. Reserve MustParseUserID for tests and initialization.
func MustParseUserID(s string) UserID {
	return UserID{id: MustParseNonNil(s)}
}

// UserIDFromUUID wraps a non-nil [UUID] as a [UserID], returning [ErrNilUUID]
// when id is [Nil].
func UserIDFromUUID(id UUID) (UserID, error) {
	if err := id.Validate(); err != nil {
		return UserID{}, err
	}
	return UserID{id: id}, nil
}

// UserIDFromBytes decodes a 16-byte big-endian non-nil RFC 9562 byte slice into
// a [UserID].
func UserIDFromBytes(b []byte) (UserID, error) {
	id, err := FromBytesNonNil(b)
	if err != nil {
		return UserID{}, err
	}
	return UserID{id: id}, nil
}

// UserIDFromPgUUID converts a valid non-nil pgx/v5 [pgtype.UUID] into a
// [UserID], returning [ErrNilUUID] on NULL or all-zero bytes.
func UserIDFromPgUUID(v pgtype.UUID) (UserID, error) {
	id, err := FromPgUUID(v)
	if err != nil {
		return UserID{}, err
	}
	return UserID{id: id}, nil
}

// UUID returns the underlying [UUID] value.
func (u UserID) UUID() UUID { return u.id }

// String returns the canonical lowercase 36-character RFC 9562 UUID string.
func (u UserID) String() string { return u.id.String() }

// Bytes returns a copy of the 16-byte big-endian RFC 9562 representation.
func (u UserID) Bytes() [16]byte { return u.id.Bytes() }

// IsNil reports whether u is the zero/nil [UserID].
func (u UserID) IsNil() bool { return u.id.IsNil() }

// IsZero reports whether u is the zero value, enabling Go's encoding/json omitzero tag.
func (u UserID) IsZero() bool { return u.id.IsZero() }

// Validate returns [ErrNilUUID] if u is nil, and nil otherwise.
func (u UserID) Validate() error { return u.id.Validate() }

// Compare compares u and other in canonical unsigned byte order (-1, 0, +1).
func (u UserID) Compare(other UserID) int { return u.id.Compare(other.id) }

// LogValue implements [slog.LogValuer], emitting the canonical lowercase 36-character string.
func (u UserID) LogValue() slog.Value { return u.id.LogValue() }

// PgUUID converts u to a pgx/v5 [pgtype.UUID].
func (u UserID) PgUUID() pgtype.UUID { return u.id.PgUUID() }

// UUIDValue implements [pgtype.UUIDValuer], rejecting a nil [UserID] with [ErrNilUUID].
func (u UserID) UUIDValue() (pgtype.UUID, error) { return u.id.UUIDValue() }

// ScanUUID implements [pgtype.UUIDScanner], rejecting SQL NULL and nil UUIDs.
func (u *UserID) ScanUUID(v pgtype.UUID) error {
	if u == nil {
		return fmt.Errorf("%w: nil destination pointer", ErrInvalidUUID)
	}
	return u.id.ScanUUID(v)
}

// Value implements [driver.Valuer] for database/sql, returning the canonical lowercase string.
func (u UserID) Value() (driver.Value, error) { return u.id.Value() }

// Scan implements [sql.Scanner], accepting SQLite TEXT/BLOB and PostgreSQL UUID values.
func (u *UserID) Scan(src any) error {
	if u == nil {
		return fmt.Errorf("%w: nil destination pointer", ErrInvalidUUID)
	}
	return u.id.Scan(src)
}

// SQLiteText returns the canonical lowercase 36-character string for SQLite TEXT binding.
func (u UserID) SQLiteText() (string, error) { return u.id.SQLiteText() }

// SQLiteBlob returns a fresh 16-byte slice for compact SQLite BLOB binding.
func (u UserID) SQLiteBlob() ([]byte, error) { return u.id.SQLiteBlob() }

// MarshalText implements [encoding.TextMarshaler], rejecting nil with [ErrNilUUID].
func (u UserID) MarshalText() ([]byte, error) { return u.id.MarshalText() }

// UnmarshalText implements [encoding.TextUnmarshaler], strictly rejecting nil and malformed input.
func (u *UserID) UnmarshalText(text []byte) error {
	if u == nil {
		return fmt.Errorf("%w: nil destination pointer", ErrInvalidUUID)
	}
	return u.id.UnmarshalText(text)
}

// MarshalJSON implements [json.Marshaler], rejecting nil with [ErrNilUUID].
func (u UserID) MarshalJSON() ([]byte, error) { return u.id.MarshalJSON() }

// UnmarshalJSON implements [json.Unmarshaler], rejecting JSON null, nil UUID, and malformed input.
func (u *UserID) UnmarshalJSON(data []byte) error {
	if u == nil {
		return fmt.Errorf("%w: nil destination pointer", ErrInvalidUUID)
	}
	return u.id.UnmarshalJSON(data)
}

// MarshalBinary implements [encoding.BinaryMarshaler], returning 16 big-endian bytes.
func (u UserID) MarshalBinary() ([]byte, error) { return u.id.MarshalBinary() }

// UnmarshalBinary implements [encoding.BinaryUnmarshaler], decoding 16 big-endian non-nil bytes.
func (u *UserID) UnmarshalBinary(data []byte) error {
	if u == nil {
		return fmt.Errorf("%w: nil destination pointer", ErrInvalidUUID)
	}
	return u.id.UnmarshalBinary(data)
}

// GroupID is a strongly typed RFC 9562 UUIDv7 identifier for a PrincessPink
// RPG campaign Group managed by a Game Master (ADR-0007, ADR-0010).
type GroupID struct {
	id UUID
}

// NewGroupID generates a new monotonically ordered RFC 9562 UUIDv7 wrapped as a
// [GroupID]. It is safe for concurrent use.
func NewGroupID() (GroupID, error) {
	id, err := NewV7()
	if err != nil {
		return GroupID{}, err
	}
	return GroupID{id: id}, nil
}

// ParseGroupID strictly parses a canonical non-nil 36-character RFC 9562 UUID
// string into a [GroupID], returning [ErrInvalidUUID] or [ErrNilUUID] on error.
func ParseGroupID(s string) (GroupID, error) {
	id, err := ParseNonNil(s)
	if err != nil {
		return GroupID{}, err
	}
	return GroupID{id: id}, nil
}

// MustParseGroupID parses a canonical non-nil 36-character UUID string into a
// [GroupID] and panics on error. Reserve MustParseGroupID for tests and initialization.
func MustParseGroupID(s string) GroupID {
	return GroupID{id: MustParseNonNil(s)}
}

// GroupIDFromUUID wraps a non-nil [UUID] as a [GroupID], returning [ErrNilUUID]
// when id is [Nil].
func GroupIDFromUUID(id UUID) (GroupID, error) {
	if err := id.Validate(); err != nil {
		return GroupID{}, err
	}
	return GroupID{id: id}, nil
}

// GroupIDFromBytes decodes a 16-byte big-endian non-nil RFC 9562 byte slice
// into a [GroupID].
func GroupIDFromBytes(b []byte) (GroupID, error) {
	id, err := FromBytesNonNil(b)
	if err != nil {
		return GroupID{}, err
	}
	return GroupID{id: id}, nil
}

// GroupIDFromPgUUID converts a valid non-nil pgx/v5 [pgtype.UUID] into a
// [GroupID], returning [ErrNilUUID] on NULL or all-zero bytes.
func GroupIDFromPgUUID(v pgtype.UUID) (GroupID, error) {
	id, err := FromPgUUID(v)
	if err != nil {
		return GroupID{}, err
	}
	return GroupID{id: id}, nil
}

// UUID returns the underlying [UUID] value.
func (g GroupID) UUID() UUID { return g.id }

// String returns the canonical lowercase 36-character RFC 9562 UUID string.
func (g GroupID) String() string { return g.id.String() }

// Bytes returns a copy of the 16-byte big-endian RFC 9562 representation.
func (g GroupID) Bytes() [16]byte { return g.id.Bytes() }

// IsNil reports whether g is the zero/nil [GroupID].
func (g GroupID) IsNil() bool { return g.id.IsNil() }

// IsZero reports whether g is the zero value, enabling Go's encoding/json omitzero tag.
func (g GroupID) IsZero() bool { return g.id.IsZero() }

// Validate returns [ErrNilUUID] if g is nil, and nil otherwise.
func (g GroupID) Validate() error { return g.id.Validate() }

// Compare compares g and other in canonical unsigned byte order (-1, 0, +1).
func (g GroupID) Compare(other GroupID) int { return g.id.Compare(other.id) }

// LogValue implements [slog.LogValuer], emitting the canonical lowercase 36-character string.
func (g GroupID) LogValue() slog.Value { return g.id.LogValue() }

// PgUUID converts g to a pgx/v5 [pgtype.UUID].
func (g GroupID) PgUUID() pgtype.UUID { return g.id.PgUUID() }

// UUIDValue implements [pgtype.UUIDValuer], rejecting a nil [GroupID] with [ErrNilUUID].
func (g GroupID) UUIDValue() (pgtype.UUID, error) { return g.id.UUIDValue() }

// ScanUUID implements [pgtype.UUIDScanner], rejecting SQL NULL and nil UUIDs.
func (g *GroupID) ScanUUID(v pgtype.UUID) error {
	if g == nil {
		return fmt.Errorf("%w: nil destination pointer", ErrInvalidUUID)
	}
	return g.id.ScanUUID(v)
}

// Value implements [driver.Valuer] for database/sql, returning the canonical lowercase string.
func (g GroupID) Value() (driver.Value, error) { return g.id.Value() }

// Scan implements [sql.Scanner], accepting SQLite TEXT/BLOB and PostgreSQL UUID values.
func (g *GroupID) Scan(src any) error {
	if g == nil {
		return fmt.Errorf("%w: nil destination pointer", ErrInvalidUUID)
	}
	return g.id.Scan(src)
}

// SQLiteText returns the canonical lowercase 36-character string for SQLite TEXT binding.
func (g GroupID) SQLiteText() (string, error) { return g.id.SQLiteText() }

// SQLiteBlob returns a fresh 16-byte slice for compact SQLite BLOB binding.
func (g GroupID) SQLiteBlob() ([]byte, error) { return g.id.SQLiteBlob() }

// MarshalText implements [encoding.TextMarshaler], rejecting nil with [ErrNilUUID].
func (g GroupID) MarshalText() ([]byte, error) { return g.id.MarshalText() }

// UnmarshalText implements [encoding.TextUnmarshaler], strictly rejecting nil and malformed input.
func (g *GroupID) UnmarshalText(text []byte) error {
	if g == nil {
		return fmt.Errorf("%w: nil destination pointer", ErrInvalidUUID)
	}
	return g.id.UnmarshalText(text)
}

// MarshalJSON implements [json.Marshaler], rejecting nil with [ErrNilUUID].
func (g GroupID) MarshalJSON() ([]byte, error) { return g.id.MarshalJSON() }

// UnmarshalJSON implements [json.Unmarshaler], rejecting JSON null, nil UUID, and malformed input.
func (g *GroupID) UnmarshalJSON(data []byte) error {
	if g == nil {
		return fmt.Errorf("%w: nil destination pointer", ErrInvalidUUID)
	}
	return g.id.UnmarshalJSON(data)
}

// MarshalBinary implements [encoding.BinaryMarshaler], returning 16 big-endian bytes.
func (g GroupID) MarshalBinary() ([]byte, error) { return g.id.MarshalBinary() }

// UnmarshalBinary implements [encoding.BinaryUnmarshaler], decoding 16 big-endian non-nil bytes.
func (g *GroupID) UnmarshalBinary(data []byte) error {
	if g == nil {
		return fmt.Errorf("%w: nil destination pointer", ErrInvalidUUID)
	}
	return g.id.UnmarshalBinary(data)
}

// WorldServerID is a strongly typed RFC 9562 UUIDv7 identifier for a World Chat
// server registered in chat-world-registry (ADR-0002, ADR-0007).
type WorldServerID struct {
	id UUID
}

// NewWorldServerID generates a new monotonically ordered RFC 9562 UUIDv7
// wrapped as a [WorldServerID]. It is safe for concurrent use.
func NewWorldServerID() (WorldServerID, error) {
	id, err := NewV7()
	if err != nil {
		return WorldServerID{}, err
	}
	return WorldServerID{id: id}, nil
}

// ParseWorldServerID strictly parses a canonical non-nil 36-character RFC 9562
// UUID string into a [WorldServerID], returning [ErrInvalidUUID] or [ErrNilUUID]
// on error.
func ParseWorldServerID(s string) (WorldServerID, error) {
	id, err := ParseNonNil(s)
	if err != nil {
		return WorldServerID{}, err
	}
	return WorldServerID{id: id}, nil
}

// MustParseWorldServerID parses a canonical non-nil 36-character UUID string
// into a [WorldServerID] and panics on error. Reserve MustParseWorldServerID
// for tests and initialization.
func MustParseWorldServerID(s string) WorldServerID {
	return WorldServerID{id: MustParseNonNil(s)}
}

// WorldServerIDFromUUID wraps a non-nil [UUID] as a [WorldServerID], returning
// [ErrNilUUID] when id is [Nil].
func WorldServerIDFromUUID(id UUID) (WorldServerID, error) {
	if err := id.Validate(); err != nil {
		return WorldServerID{}, err
	}
	return WorldServerID{id: id}, nil
}

// WorldServerIDFromBytes decodes a 16-byte big-endian non-nil RFC 9562 byte
// slice into a [WorldServerID].
func WorldServerIDFromBytes(b []byte) (WorldServerID, error) {
	id, err := FromBytesNonNil(b)
	if err != nil {
		return WorldServerID{}, err
	}
	return WorldServerID{id: id}, nil
}

// WorldServerIDFromPgUUID converts a valid non-nil pgx/v5 [pgtype.UUID] into a
// [WorldServerID], returning [ErrNilUUID] on NULL or all-zero bytes.
func WorldServerIDFromPgUUID(v pgtype.UUID) (WorldServerID, error) {
	id, err := FromPgUUID(v)
	if err != nil {
		return WorldServerID{}, err
	}
	return WorldServerID{id: id}, nil
}

// UUID returns the underlying [UUID] value.
func (w WorldServerID) UUID() UUID { return w.id }

// String returns the canonical lowercase 36-character RFC 9562 UUID string.
func (w WorldServerID) String() string { return w.id.String() }

// Bytes returns a copy of the 16-byte big-endian RFC 9562 representation.
func (w WorldServerID) Bytes() [16]byte { return w.id.Bytes() }

// IsNil reports whether w is the zero/nil [WorldServerID].
func (w WorldServerID) IsNil() bool { return w.id.IsNil() }

// IsZero reports whether w is the zero value, enabling Go's encoding/json omitzero tag.
func (w WorldServerID) IsZero() bool { return w.id.IsZero() }

// Validate returns [ErrNilUUID] if w is nil, and nil otherwise.
func (w WorldServerID) Validate() error { return w.id.Validate() }

// Compare compares w and other in canonical unsigned byte order (-1, 0, +1).
func (w WorldServerID) Compare(other WorldServerID) int { return w.id.Compare(other.id) }

// LogValue implements [slog.LogValuer], emitting the canonical lowercase 36-character string.
func (w WorldServerID) LogValue() slog.Value { return w.id.LogValue() }

// PgUUID converts w to a pgx/v5 [pgtype.UUID].
func (w WorldServerID) PgUUID() pgtype.UUID { return w.id.PgUUID() }

// UUIDValue implements [pgtype.UUIDValuer], rejecting a nil [WorldServerID] with [ErrNilUUID].
func (w WorldServerID) UUIDValue() (pgtype.UUID, error) { return w.id.UUIDValue() }

// ScanUUID implements [pgtype.UUIDScanner], rejecting SQL NULL and nil UUIDs.
func (w *WorldServerID) ScanUUID(v pgtype.UUID) error {
	if w == nil {
		return fmt.Errorf("%w: nil destination pointer", ErrInvalidUUID)
	}
	return w.id.ScanUUID(v)
}

// Value implements [driver.Valuer] for database/sql, returning the canonical lowercase string.
func (w WorldServerID) Value() (driver.Value, error) { return w.id.Value() }

// Scan implements [sql.Scanner], accepting SQLite TEXT/BLOB and PostgreSQL UUID values.
func (w *WorldServerID) Scan(src any) error {
	if w == nil {
		return fmt.Errorf("%w: nil destination pointer", ErrInvalidUUID)
	}
	return w.id.Scan(src)
}

// SQLiteText returns the canonical lowercase 36-character string for SQLite TEXT binding.
func (w WorldServerID) SQLiteText() (string, error) { return w.id.SQLiteText() }

// SQLiteBlob returns a fresh 16-byte slice for compact SQLite BLOB binding.
func (w WorldServerID) SQLiteBlob() ([]byte, error) { return w.id.SQLiteBlob() }

// MarshalText implements [encoding.TextMarshaler], rejecting nil with [ErrNilUUID].
func (w WorldServerID) MarshalText() ([]byte, error) { return w.id.MarshalText() }

// UnmarshalText implements [encoding.TextUnmarshaler], strictly rejecting nil and malformed input.
func (w *WorldServerID) UnmarshalText(text []byte) error {
	if w == nil {
		return fmt.Errorf("%w: nil destination pointer", ErrInvalidUUID)
	}
	return w.id.UnmarshalText(text)
}

// MarshalJSON implements [json.Marshaler], rejecting nil with [ErrNilUUID].
func (w WorldServerID) MarshalJSON() ([]byte, error) { return w.id.MarshalJSON() }

// UnmarshalJSON implements [json.Unmarshaler], rejecting JSON null, nil UUID, and malformed input.
func (w *WorldServerID) UnmarshalJSON(data []byte) error {
	if w == nil {
		return fmt.Errorf("%w: nil destination pointer", ErrInvalidUUID)
	}
	return w.id.UnmarshalJSON(data)
}

// MarshalBinary implements [encoding.BinaryMarshaler], returning 16 big-endian bytes.
func (w WorldServerID) MarshalBinary() ([]byte, error) { return w.id.MarshalBinary() }

// UnmarshalBinary implements [encoding.BinaryUnmarshaler], decoding 16 big-endian non-nil bytes.
func (w *WorldServerID) UnmarshalBinary(data []byte) error {
	if w == nil {
		return fmt.Errorf("%w: nil destination pointer", ErrInvalidUUID)
	}
	return w.id.UnmarshalBinary(data)
}

// CorrelationID is a strongly typed RFC 9562 UUIDv7 identifier linking HTTP,
// gRPC, NATS JetStream, audit log, and RFC 9457 error records across a single
// request or simulation workflow (ADR-0003, ADR-0007).
type CorrelationID struct {
	id UUID
}

// NewCorrelationID generates a new monotonically ordered RFC 9562 UUIDv7
// wrapped as a [CorrelationID]. It is safe for concurrent use.
func NewCorrelationID() (CorrelationID, error) {
	id, err := NewV7()
	if err != nil {
		return CorrelationID{}, err
	}
	return CorrelationID{id: id}, nil
}

// ParseCorrelationID strictly parses a canonical non-nil 36-character RFC 9562
// UUID string into a [CorrelationID], returning [ErrInvalidUUID] or
// [ErrNilUUID] on error.
func ParseCorrelationID(s string) (CorrelationID, error) {
	id, err := ParseNonNil(s)
	if err != nil {
		return CorrelationID{}, err
	}
	return CorrelationID{id: id}, nil
}

// MustParseCorrelationID parses a canonical non-nil 36-character UUID string
// into a [CorrelationID] and panics on error. Reserve MustParseCorrelationID
// for tests and initialization.
func MustParseCorrelationID(s string) CorrelationID {
	return CorrelationID{id: MustParseNonNil(s)}
}

// CorrelationIDFromUUID wraps a non-nil [UUID] as a [CorrelationID], returning
// [ErrNilUUID] when id is [Nil].
func CorrelationIDFromUUID(id UUID) (CorrelationID, error) {
	if err := id.Validate(); err != nil {
		return CorrelationID{}, err
	}
	return CorrelationID{id: id}, nil
}

// CorrelationIDFromBytes decodes a 16-byte big-endian non-nil RFC 9562 byte
// slice into a [CorrelationID].
func CorrelationIDFromBytes(b []byte) (CorrelationID, error) {
	id, err := FromBytesNonNil(b)
	if err != nil {
		return CorrelationID{}, err
	}
	return CorrelationID{id: id}, nil
}

// CorrelationIDFromPgUUID converts a valid non-nil pgx/v5 [pgtype.UUID] into a
// [CorrelationID], returning [ErrNilUUID] on NULL or all-zero bytes.
func CorrelationIDFromPgUUID(v pgtype.UUID) (CorrelationID, error) {
	id, err := FromPgUUID(v)
	if err != nil {
		return CorrelationID{}, err
	}
	return CorrelationID{id: id}, nil
}

// UUID returns the underlying [UUID] value.
func (c CorrelationID) UUID() UUID { return c.id }

// String returns the canonical lowercase 36-character RFC 9562 UUID string.
func (c CorrelationID) String() string { return c.id.String() }

// Bytes returns a copy of the 16-byte big-endian RFC 9562 representation.
func (c CorrelationID) Bytes() [16]byte { return c.id.Bytes() }

// IsNil reports whether c is the zero/nil [CorrelationID].
func (c CorrelationID) IsNil() bool { return c.id.IsNil() }

// IsZero reports whether c is the zero value, enabling Go's encoding/json omitzero tag.
func (c CorrelationID) IsZero() bool { return c.id.IsZero() }

// Validate returns [ErrNilUUID] if c is nil, and nil otherwise.
func (c CorrelationID) Validate() error { return c.id.Validate() }

// Compare compares c and other in canonical unsigned byte order (-1, 0, +1).
func (c CorrelationID) Compare(other CorrelationID) int { return c.id.Compare(other.id) }

// LogValue implements [slog.LogValuer], emitting the canonical lowercase 36-character string.
func (c CorrelationID) LogValue() slog.Value { return c.id.LogValue() }

// PgUUID converts c to a pgx/v5 [pgtype.UUID].
func (c CorrelationID) PgUUID() pgtype.UUID { return c.id.PgUUID() }

// UUIDValue implements [pgtype.UUIDValuer], rejecting a nil [CorrelationID] with [ErrNilUUID].
func (c CorrelationID) UUIDValue() (pgtype.UUID, error) { return c.id.UUIDValue() }

// ScanUUID implements [pgtype.UUIDScanner], rejecting SQL NULL and nil UUIDs.
func (c *CorrelationID) ScanUUID(v pgtype.UUID) error {
	if c == nil {
		return fmt.Errorf("%w: nil destination pointer", ErrInvalidUUID)
	}
	return c.id.ScanUUID(v)
}

// Value implements [driver.Valuer] for database/sql, returning the canonical lowercase string.
func (c CorrelationID) Value() (driver.Value, error) { return c.id.Value() }

// Scan implements [sql.Scanner], accepting SQLite TEXT/BLOB and PostgreSQL UUID values.
func (c *CorrelationID) Scan(src any) error {
	if c == nil {
		return fmt.Errorf("%w: nil destination pointer", ErrInvalidUUID)
	}
	return c.id.Scan(src)
}

// SQLiteText returns the canonical lowercase 36-character string for SQLite TEXT binding.
func (c CorrelationID) SQLiteText() (string, error) { return c.id.SQLiteText() }

// SQLiteBlob returns a fresh 16-byte slice for compact SQLite BLOB binding.
func (c CorrelationID) SQLiteBlob() ([]byte, error) { return c.id.SQLiteBlob() }

// MarshalText implements [encoding.TextMarshaler], rejecting nil with [ErrNilUUID].
func (c CorrelationID) MarshalText() ([]byte, error) { return c.id.MarshalText() }

// UnmarshalText implements [encoding.TextUnmarshaler], strictly rejecting nil and malformed input.
func (c *CorrelationID) UnmarshalText(text []byte) error {
	if c == nil {
		return fmt.Errorf("%w: nil destination pointer", ErrInvalidUUID)
	}
	return c.id.UnmarshalText(text)
}

// MarshalJSON implements [json.Marshaler], rejecting nil with [ErrNilUUID].
func (c CorrelationID) MarshalJSON() ([]byte, error) { return c.id.MarshalJSON() }

// UnmarshalJSON implements [json.Unmarshaler], rejecting JSON null, nil UUID, and malformed input.
func (c *CorrelationID) UnmarshalJSON(data []byte) error {
	if c == nil {
		return fmt.Errorf("%w: nil destination pointer", ErrInvalidUUID)
	}
	return c.id.UnmarshalJSON(data)
}

// MarshalBinary implements [encoding.BinaryMarshaler], returning 16 big-endian bytes.
func (c CorrelationID) MarshalBinary() ([]byte, error) { return c.id.MarshalBinary() }

// UnmarshalBinary implements [encoding.BinaryUnmarshaler], decoding 16 big-endian non-nil bytes.
func (c *CorrelationID) UnmarshalBinary(data []byte) error {
	if c == nil {
		return fmt.Errorf("%w: nil destination pointer", ErrInvalidUUID)
	}
	return c.id.UnmarshalBinary(data)
}
