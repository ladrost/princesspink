// SPDX-License-Identifier: BSD-3-Clause

package uuid_test

import (
	"bytes"
	"database/sql"
	"database/sql/driver"
	"encoding"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"testing"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/ladrost/princesspink/libs/uuid"
)

type domainIDSpec struct {
	name          string
	newID         func() (any, error)
	parse         func(string) (any, error)
	mustParse     func(string) any
	fromUUID      func(uuid.UUID) (any, error)
	fromBytes     func([]byte) (any, error)
	fromPgUUID    func(pgtype.UUID) (any, error)
	zero          func() any
	newPtr        func() any
	toUUID        func(any) uuid.UUID
	isNil         func(any) bool
	isZero        func(any) bool
	validate      func(any) error
	bytes         func(any) [16]byte
	pgUUID        func(any) pgtype.UUID
	sqliteText    func(any) (string, error)
	sqliteBlob    func(any) ([]byte, error)
	compare       func(a, b any) int
	deref         func(any) any
	checkNilPtrOp func(t *testing.T)
}

type domainIDValue[T any] interface {
	comparable
	UUID() uuid.UUID
	IsNil() bool
	IsZero() bool
	Validate() error
	Bytes() [16]byte
	PgUUID() pgtype.UUID
	SQLiteText() (string, error)
	SQLiteBlob() ([]byte, error)
	Compare(T) int
}

type domainIDPointer[T any] interface {
	*T
	sql.Scanner
	pgtype.UUIDScanner
	encoding.TextUnmarshaler
	json.Unmarshaler
	encoding.BinaryUnmarshaler
}

func makeDomainSpec[T domainIDValue[T], P domainIDPointer[T]](
	name string,
	newID func() (T, error),
	parse func(string) (T, error),
	mustParse func(string) T,
	fromUUID func(uuid.UUID) (T, error),
	fromBytes func([]byte) (T, error),
	fromPgUUID func(pgtype.UUID) (T, error),
) domainIDSpec {
	return domainIDSpec{
		name:       name,
		newID:      func() (any, error) { return newID() },
		parse:      func(s string) (any, error) { return parse(s) },
		mustParse:  func(s string) any { return mustParse(s) },
		fromUUID:   func(u uuid.UUID) (any, error) { return fromUUID(u) },
		fromBytes:  func(b []byte) (any, error) { return fromBytes(b) },
		fromPgUUID: func(v pgtype.UUID) (any, error) { return fromPgUUID(v) },
		zero: func() any {
			var zero T
			return zero
		},
		newPtr:     func() any { return new(T) },
		toUUID:     func(v any) uuid.UUID { return mustAssert[T](v).UUID() },
		isNil:      func(v any) bool { return mustAssert[T](v).IsNil() },
		isZero:     func(v any) bool { return mustAssert[T](v).IsZero() },
		validate:   func(v any) error { return mustAssert[T](v).Validate() },
		bytes:      func(v any) [16]byte { return mustAssert[T](v).Bytes() },
		pgUUID:     func(v any) pgtype.UUID { return mustAssert[T](v).PgUUID() },
		sqliteText: func(v any) (string, error) { return mustAssert[T](v).SQLiteText() },
		sqliteBlob: func(v any) ([]byte, error) { return mustAssert[T](v).SQLiteBlob() },
		compare:    func(a, b any) int { return mustAssert[T](a).Compare(mustAssert[T](b)) },
		deref:      func(p any) any { return *mustAssert[*T](p) },
		checkNilPtrOp: func(t *testing.T) {
			t.Helper()
			var p P
			assertNilPtrErrors(t, p)
		},
	}
}

func allDomainSpecs() []domainIDSpec {
	return []domainIDSpec{
		makeDomainSpec[uuid.CharacterID, *uuid.CharacterID]("CharacterID", uuid.NewCharacterID, uuid.ParseCharacterID, uuid.MustParseCharacterID, uuid.CharacterIDFromUUID, uuid.CharacterIDFromBytes, uuid.CharacterIDFromPgUUID),
		makeDomainSpec[uuid.UserID, *uuid.UserID]("UserID", uuid.NewUserID, uuid.ParseUserID, uuid.MustParseUserID, uuid.UserIDFromUUID, uuid.UserIDFromBytes, uuid.UserIDFromPgUUID),
		makeDomainSpec[uuid.GroupID, *uuid.GroupID]("GroupID", uuid.NewGroupID, uuid.ParseGroupID, uuid.MustParseGroupID, uuid.GroupIDFromUUID, uuid.GroupIDFromBytes, uuid.GroupIDFromPgUUID),
		makeDomainSpec[uuid.WorldServerID, *uuid.WorldServerID]("WorldServerID", uuid.NewWorldServerID, uuid.ParseWorldServerID, uuid.MustParseWorldServerID, uuid.WorldServerIDFromUUID, uuid.WorldServerIDFromBytes, uuid.WorldServerIDFromPgUUID),
		makeDomainSpec[uuid.CorrelationID, *uuid.CorrelationID]("CorrelationID", uuid.NewCorrelationID, uuid.ParseCorrelationID, uuid.MustParseCorrelationID, uuid.CorrelationIDFromUUID, uuid.CorrelationIDFromBytes, uuid.CorrelationIDFromPgUUID),
	}
}

func TestTypedDomainIdentifiersRoundTrips(t *testing.T) {
	pgMap := pgtype.NewMap()

	for _, spec := range allDomainSpecs() {
		t.Run(spec.name, func(t *testing.T) {
			// Generation & monotonic ordering.
			first, err := spec.newID()
			if err != nil {
				t.Fatalf("New() err: %v", err)
			}
			second, err := spec.newID()
			if err != nil {
				t.Fatalf("second New() err: %v", err)
			}
			if !spec.toUUID(first).IsV7() || !spec.toUUID(second).IsV7() {
				t.Fatalf("New() did not produce RFC 9562 UUIDv7")
			}
			if spec.compare(first, second) >= 0 {
				t.Fatalf("Compare(first, second) >= 0: first=%v second=%v", first, second)
			}

			// Zero / nil rejection.
			zero := spec.zero()
			if !spec.isNil(zero) || !spec.isZero(zero) {
				t.Fatal("zero value must report IsNil()==true and IsZero()==true")
			}
			if err = spec.validate(zero); !errors.Is(err, uuid.ErrNilUUID) {
				t.Fatalf("zero.Validate() err = %v, want ErrNilUUID", err)
			}
			if _, err = spec.parse(nilUUIDStr); !errors.Is(err, uuid.ErrNilUUID) {
				t.Fatalf("Parse(nil) err = %v, want ErrNilUUID", err)
			}
			if _, err = spec.parse("malformed"); !errors.Is(err, uuid.ErrInvalidUUID) {
				t.Fatalf("Parse(malformed) err = %v, want ErrInvalidUUID", err)
			}
			if _, err = spec.fromUUID(uuid.Nil); !errors.Is(err, uuid.ErrNilUUID) {
				t.Fatalf("FromUUID(Nil) err = %v, want ErrNilUUID", err)
			}
			if _, err = spec.fromBytes(make([]byte, 16)); !errors.Is(err, uuid.ErrNilUUID) {
				t.Fatalf("FromBytes(zero) err = %v, want ErrNilUUID", err)
			}
			if _, err = spec.fromBytes([]byte{1, 2}); !errors.Is(err, uuid.ErrInvalidUUID) {
				t.Fatalf("FromBytes(short) err = %v, want ErrInvalidUUID", err)
			}
			if _, err = spec.fromPgUUID(pgtype.UUID{Valid: false}); !errors.Is(err, uuid.ErrNilUUID) {
				t.Fatalf("FromPgUUID(invalid) err = %v, want ErrNilUUID", err)
			}

			// Parse uppercase normalizes to lowercase canonical string.
			parsed, err := spec.parse(sampleV7Upper)
			if err != nil {
				t.Fatalf("Parse(upper) err: %v", err)
			}
			if str := mustAssert[fmt.Stringer](parsed).String(); str != sampleV7Lower {
				t.Fatalf("String() = %q, want %q", str, sampleV7Lower)
			}
			if must := spec.mustParse(sampleV7Lower); must != parsed {
				t.Fatalf("MustParse() = %v, want %v", must, parsed)
			}
			expectPanic(t, spec.name+" MustParse nil", func() {
				_ = spec.mustParse(nilUUIDStr)
			})

			// Constructors from UUID, bytes, and pgtype.UUID.
			baseUUID := uuid.MustParseNonNil(sampleV7Lower)
			if fromU, errU := spec.fromUUID(baseUUID); errU != nil || fromU != parsed {
				t.Fatalf("FromUUID = (%v, %v), want %v", fromU, errU, parsed)
			}
			rawBytes := spec.bytes(parsed)
			if fromB, errB := spec.fromBytes(rawBytes[:]); errB != nil || fromB != parsed {
				t.Fatalf("FromBytes = (%v, %v), want %v", fromB, errB, parsed)
			}
			if fromPG, errPG := spec.fromPgUUID(spec.pgUUID(parsed)); errPG != nil || fromPG != parsed {
				t.Fatalf("FromPgUUID = (%v, %v), want %v", fromPG, errPG, parsed)
			}

			// SQLite TEXT and BLOB helpers + database/sql round-trip.
			txt, err := spec.sqliteText(parsed)
			if err != nil || txt != sampleV7Lower {
				t.Fatalf("SQLiteText() = (%q, %v), want %q", txt, err, sampleV7Lower)
			}
			blob, err := spec.sqliteBlob(parsed)
			if err != nil || len(blob) != 16 {
				t.Fatalf("SQLiteBlob() = (len %d, %v), want len 16", len(blob), err)
			}
			if _, err = spec.sqliteText(zero); !errors.Is(err, uuid.ErrNilUUID) {
				t.Fatalf("zero.SQLiteText() err = %v, want ErrNilUUID", err)
			}
			if _, err = spec.sqliteBlob(zero); !errors.Is(err, uuid.ErrNilUUID) {
				t.Fatalf("zero.SQLiteBlob() err = %v, want ErrNilUUID", err)
			}

			valuer := mustAssert[driver.Valuer](parsed)
			sqlVal, err := valuer.Value()
			if err != nil || sqlVal != sampleV7Lower {
				t.Fatalf("Value() = (%#v, %v), want %q", sqlVal, err, sampleV7Lower)
			}
			if _, err = mustAssert[driver.Valuer](zero).Value(); !errors.Is(err, uuid.ErrNilUUID) {
				t.Fatalf("zero.Value() err = %v, want ErrNilUUID", err)
			}

			for _, scanSrc := range []any{sampleV7Lower, sampleV7Upper, []byte(sampleV7Lower), blob, rawBytes} {
				dstPtr := spec.newPtr()
				scanner := mustAssert[sql.Scanner](dstPtr)
				if err = scanner.Scan(scanSrc); err != nil {
					t.Fatalf("Scan(%T) err: %v", scanSrc, err)
				}
				if spec.deref(dstPtr) != parsed {
					t.Fatalf("Scan(%T) = %v, want %v", scanSrc, spec.deref(dstPtr), parsed)
				}
			}

			// pgx/v5 pgtype.UUID binary and text round-trip.
			for _, format := range []int16{pgtype.BinaryFormatCode, pgtype.TextFormatCode} {
				encoded, encErr := pgMap.Encode(pgtype.UUIDOID, format, parsed, nil)
				if encErr != nil {
					t.Fatalf("pgtype Encode(format=%d) err: %v", format, encErr)
				}
				dstPtr := spec.newPtr()
				if decErr := pgMap.Scan(pgtype.UUIDOID, format, encoded, dstPtr); decErr != nil {
					t.Fatalf("pgtype Scan(format=%d) err: %v", format, decErr)
				}
				if spec.deref(dstPtr) != parsed {
					t.Fatalf("pgtype round-trip = %v, want %v", spec.deref(dstPtr), parsed)
				}
			}

			// JSON round-trip and null/nil rejection.
			rawJSON, err := json.Marshal(parsed)
			if err != nil || string(rawJSON) != `"`+sampleV7Lower+`"` {
				t.Fatalf("json.Marshal = (%s, %v), want %q", rawJSON, err, `"`+sampleV7Lower+`"`)
			}
			if _, err = json.Marshal(zero); !errors.Is(err, uuid.ErrNilUUID) {
				t.Fatalf("json.Marshal(zero) err = %v, want ErrNilUUID", err)
			}
			jsonDst := spec.newPtr()
			if err = json.Unmarshal(rawJSON, jsonDst); err != nil || spec.deref(jsonDst) != parsed {
				t.Fatalf("json.Unmarshal = (%v, %v), want %v", spec.deref(jsonDst), err, parsed)
			}
			if err = mustAssert[json.Unmarshaler](jsonDst).UnmarshalJSON([]byte(`null`)); !errors.Is(err, uuid.ErrNilUUID) {
				t.Fatalf("UnmarshalJSON(null) err = %v, want ErrNilUUID", err)
			}

			// Text round-trip.
			textBytes, err := mustAssert[encoding.TextMarshaler](parsed).MarshalText()
			if err != nil || string(textBytes) != sampleV7Lower {
				t.Fatalf("MarshalText = (%q, %v)", textBytes, err)
			}
			textDst := spec.newPtr()
			if err = mustAssert[encoding.TextUnmarshaler](textDst).UnmarshalText(textBytes); err != nil || spec.deref(textDst) != parsed {
				t.Fatalf("UnmarshalText = (%v, %v)", spec.deref(textDst), err)
			}

			// Binary round-trip.
			binBytes, err := mustAssert[encoding.BinaryMarshaler](parsed).MarshalBinary()
			if err != nil || len(binBytes) != 16 {
				t.Fatalf("MarshalBinary = (len %d, %v)", len(binBytes), err)
			}
			binDst := spec.newPtr()
			if err = mustAssert[encoding.BinaryUnmarshaler](binDst).UnmarshalBinary(binBytes); err != nil || spec.deref(binDst) != parsed {
				t.Fatalf("UnmarshalBinary = (%v, %v)", spec.deref(binDst), err)
			}

			// slog.LogValuer emits canonical lowercase 36-char string.
			var logBuf bytes.Buffer
			logger := slog.New(slog.NewJSONHandler(&logBuf, nil))
			logger.InfoContext(t.Context(), "domain id log", slog.Any("id", parsed))
			var record map[string]any
			if err = json.Unmarshal(logBuf.Bytes(), &record); err != nil {
				t.Fatalf("parse slog output: %v", err)
			}
			if got, ok := record["id"].(string); !ok || got != sampleV7Lower {
				t.Fatalf("slog id = %#v, want %q", record["id"], sampleV7Lower)
			}

			// Nil pointer destination guards.
			spec.checkNilPtrOp(t)
		})
	}
}

func assertNilPtrErrors[T interface {
	sql.Scanner
	pgtype.UUIDScanner
	encoding.TextUnmarshaler
	json.Unmarshaler
	encoding.BinaryUnmarshaler
}](t *testing.T, p T) {
	t.Helper()
	if err := p.Scan(sampleV7Lower); !errors.Is(err, uuid.ErrInvalidUUID) {
		t.Fatalf("nil Scan err = %v, want ErrInvalidUUID", err)
	}
	if err := p.ScanUUID(uuid.MustParseNonNil(sampleV7Lower).PgUUID()); !errors.Is(err, uuid.ErrInvalidUUID) {
		t.Fatalf("nil ScanUUID err = %v, want ErrInvalidUUID", err)
	}
	if err := p.UnmarshalText([]byte(sampleV7Lower)); !errors.Is(err, uuid.ErrInvalidUUID) {
		t.Fatalf("nil UnmarshalText err = %v, want ErrInvalidUUID", err)
	}
	if err := p.UnmarshalJSON([]byte(`"` + sampleV7Lower + `"`)); !errors.Is(err, uuid.ErrInvalidUUID) {
		t.Fatalf("nil UnmarshalJSON err = %v, want ErrInvalidUUID", err)
	}
	raw := uuid.MustParseNonNil(sampleV7Lower).Bytes()
	if err := p.UnmarshalBinary(raw[:]); !errors.Is(err, uuid.ErrInvalidUUID) {
		t.Fatalf("nil UnmarshalBinary err = %v, want ErrInvalidUUID", err)
	}
}

func mustAssert[T any](v any) T {
	out, ok := v.(T)
	if !ok {
		panic(fmt.Sprintf("unexpected type %T", v))
	}
	return out
}
