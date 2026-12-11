// SPDX-License-Identifier: BSD-3-Clause

package uuid_test

import (
	"bytes"
	"database/sql"
	"encoding"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/ladrost/princesspink/libs/uuid"
)

const (
	sampleV7Lower = "0193a8b2-c4d5-7e6f-8a9b-0c1d2e3f4a5b"
	sampleV7Upper = "0193A8B2-C4D5-7E6F-8A9B-0C1D2E3F4A5B"
	nilUUIDStr    = "00000000-0000-0000-0000-000000000000"
)

func TestNewAndNewV7Monotonic(t *testing.T) {
	const count = 10000

	tests := []struct {
		name string
		gen  func() (uuid.UUID, error)
	}{
		{name: "New", gen: uuid.New},
		{name: "NewV7", gen: uuid.NewV7},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			before := time.Now().UTC().Add(-time.Second)

			var prev uuid.UUID
			for i := range count {
				id, err := tc.gen()
				if err != nil {
					t.Fatalf("iteration %d: unexpected error: %v", i, err)
				}
				if id.IsNil() {
					t.Fatalf("iteration %d: generated nil UUID", i)
				}
				if id.Version() != 7 || !id.IsV7() {
					t.Fatalf("iteration %d: expected RFC 9562 UUIDv7, got version=%d string=%s", i, id.Version(), id)
				}
				if got := id.String(); got != strings.ToLower(got) || len(got) != 36 {
					t.Fatalf("iteration %d: non-canonical string %q", i, got)
				}
				ts, ok := id.Time()
				if !ok {
					t.Fatalf("iteration %d: Time() returned ok=false for UUIDv7", i)
				}
				if ts.Before(before) {
					t.Fatalf("iteration %d: extracted timestamp %v before start %v", i, ts, before)
				}
				if i > 0 {
					if prev.Compare(id) >= 0 {
						t.Fatalf("iteration %d: byte order not strictly monotonic: prev=%s curr=%s", i, prev, id)
					}
					if prev.String() >= id.String() {
						t.Fatalf("iteration %d: canonical string order not strictly monotonic: prev=%s curr=%s", i, prev, id)
					}
				}
				prev = id
			}
		})
	}
}

func TestNewV7ConcurrentUnique(t *testing.T) {
	const (
		goroutines = 16
		perWorker  = 256
	)

	results := make([][]uuid.UUID, goroutines)
	var wg sync.WaitGroup
	wg.Add(goroutines)

	for g := range goroutines {
		go func(idx int) {
			defer wg.Done()
			batch := make([]uuid.UUID, perWorker)
			for i := range perWorker {
				id, err := uuid.NewV7()
				if err != nil {
					t.Errorf("worker %d iter %d: NewV7 failed: %v", idx, i, err)
					return
				}
				batch[i] = id
			}
			results[idx] = batch
		}(g)
	}
	wg.Wait()

	seen := make(map[uuid.UUID]struct{}, goroutines*perWorker)
	for g, batch := range results {
		for i, id := range batch {
			if !id.IsV7() {
				t.Fatalf("worker %d iter %d: invalid UUIDv7 %s", g, i, id)
			}
			if _, dup := seen[id]; dup {
				t.Fatalf("duplicate UUIDv7 detected under concurrency: %s", id)
			}
			seen[id] = struct{}{}
		}
	}
}

func TestMustHelpers(t *testing.T) {
	id := uuid.MustNew()
	if !id.IsV7() {
		t.Fatalf("MustNew() did not return UUIDv7: %s", id)
	}

	if got := uuid.MustParse(nilUUIDStr); !got.IsNil() {
		t.Fatalf("MustParse(nil) = %s, want Nil", got)
	}

	if got := uuid.MustParseNonNil(sampleV7Upper); got.String() != sampleV7Lower {
		t.Fatalf("MustParseNonNil(upper) = %s, want %s", got, sampleV7Lower)
	}

	expectPanic(t, "MustParse malformed", func() {
		_ = uuid.MustParse("not-a-uuid")
	})
	expectPanic(t, "MustParseNonNil nil", func() {
		_ = uuid.MustParseNonNil(nilUUIDStr)
	})
	expectPanic(t, "MustParseNonNil malformed", func() {
		_ = uuid.MustParseNonNil("invalid")
	})
}

func TestParseAndParseNonNil(t *testing.T) {
	tests := []struct {
		name          string
		input         string
		wantParseErr  error
		wantNonNilErr error
		wantCanonical string
	}{
		{
			name:          "valid lowercase v7",
			input:         sampleV7Lower,
			wantCanonical: sampleV7Lower,
		},
		{
			name:          "valid uppercase normalized to lowercase",
			input:         sampleV7Upper,
			wantCanonical: sampleV7Lower,
		},
		{
			name:          "nil uuid accepted by Parse but rejected by ParseNonNil",
			input:         nilUUIDStr,
			wantNonNilErr: uuid.ErrNilUUID,
			wantCanonical: nilUUIDStr,
		},
		{
			name:          "empty string",
			input:         "",
			wantParseErr:  uuid.ErrInvalidUUID,
			wantNonNilErr: uuid.ErrInvalidUUID,
		},
		{
			name:          "unhyphenated 32-char hex rejected",
			input:         "0193a8b2c4d57e6f8a9b0c1d2e3f4a5b",
			wantParseErr:  uuid.ErrInvalidUUID,
			wantNonNilErr: uuid.ErrInvalidUUID,
		},
		{
			name:          "urn prefix rejected",
			input:         "urn:uuid:" + sampleV7Lower,
			wantParseErr:  uuid.ErrInvalidUUID,
			wantNonNilErr: uuid.ErrInvalidUUID,
		},
		{
			name:          "microsoft braces rejected",
			input:         "{" + sampleV7Lower + "}",
			wantParseErr:  uuid.ErrInvalidUUID,
			wantNonNilErr: uuid.ErrInvalidUUID,
		},
		{
			name:          "slash wrapped 38-char google uuid trap rejected",
			input:         "/" + sampleV7Lower + "/",
			wantParseErr:  uuid.ErrInvalidUUID,
			wantNonNilErr: uuid.ErrInvalidUUID,
		},
		{
			name:          "leading whitespace rejected",
			input:         " " + sampleV7Lower,
			wantParseErr:  uuid.ErrInvalidUUID,
			wantNonNilErr: uuid.ErrInvalidUUID,
		},
		{
			name:          "trailing newline rejected",
			input:         sampleV7Lower + "\n",
			wantParseErr:  uuid.ErrInvalidUUID,
			wantNonNilErr: uuid.ErrInvalidUUID,
		},
		{
			name:          "wrong hyphen position",
			input:         "0193a8b2c-4d5-7e6f-8a9b-0c1d2e3f4a5b",
			wantParseErr:  uuid.ErrInvalidUUID,
			wantNonNilErr: uuid.ErrInvalidUUID,
		},
		{
			name:          "non-hex character",
			input:         "0193a8b2-c4d5-7e6f-8a9b-0c1d2e3f4a5g",
			wantParseErr:  uuid.ErrInvalidUUID,
			wantNonNilErr: uuid.ErrInvalidUUID,
		},
		{
			name:          "path traversal payload",
			input:         "../../etc/passwd",
			wantParseErr:  uuid.ErrInvalidUUID,
			wantNonNilErr: uuid.ErrInvalidUUID,
		},
		{
			name:          "nul byte embedded",
			input:         "0193a8b2-c4d5-7e6f-8a9b-0c1d2e3f4a\x00b",
			wantParseErr:  uuid.ErrInvalidUUID,
			wantNonNilErr: uuid.ErrInvalidUUID,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := uuid.Parse(tc.input)
			if tc.wantParseErr != nil {
				if !errors.Is(err, tc.wantParseErr) {
					t.Fatalf("Parse(%q) err = %v, want %v", tc.input, err, tc.wantParseErr)
				}
			} else {
				if err != nil {
					t.Fatalf("Parse(%q) unexpected err: %v", tc.input, err)
				}
				if got.String() != tc.wantCanonical {
					t.Fatalf("Parse(%q).String() = %q, want %q", tc.input, got.String(), tc.wantCanonical)
				}
			}

			gotNonNil, errNonNil := uuid.ParseNonNil(tc.input)
			if tc.wantNonNilErr != nil {
				if !errors.Is(errNonNil, tc.wantNonNilErr) {
					t.Fatalf("ParseNonNil(%q) err = %v, want %v", tc.input, errNonNil, tc.wantNonNilErr)
				}
			} else {
				if errNonNil != nil {
					t.Fatalf("ParseNonNil(%q) unexpected err: %v", tc.input, errNonNil)
				}
				if gotNonNil.String() != tc.wantCanonical {
					t.Fatalf("ParseNonNil(%q).String() = %q, want %q", tc.input, gotNonNil.String(), tc.wantCanonical)
				}
			}
		})
	}
}

func TestUUIDTimeAndVersionForNonV7(t *testing.T) {
	v4 := uuid.MustParseNonNil("550e8400-e29b-41d4-a716-446655440000")
	if v4.Version() != 4 {
		t.Fatalf("Version() = %d, want 4", v4.Version())
	}
	if v4.IsV7() {
		t.Fatal("IsV7() = true for v4 UUID")
	}
	if ts, ok := v4.Time(); ok || !ts.IsZero() {
		t.Fatalf("Time() for v4 = (%v, %v), want (zero, false)", ts, ok)
	}

	if err := uuid.Nil.Validate(); !errors.Is(err, uuid.ErrNilUUID) {
		t.Fatalf("Nil.Validate() = %v, want ErrNilUUID", err)
	}
	if !uuid.Nil.IsZero() {
		t.Fatal("Nil.IsZero() = false, want true")
	}
}

func TestUUIDBinaryAndSQLiteConversions(t *testing.T) {
	orig := uuid.MustParseNonNil(sampleV7Lower)

	blob, err := orig.SQLiteBlob()
	if err != nil {
		t.Fatalf("SQLiteBlob() unexpected error: %v", err)
	}
	if len(blob) != 16 {
		t.Fatalf("SQLiteBlob() len = %d, want 16", len(blob))
	}
	// Mutating the returned slice must not affect orig.
	blobCopy := append([]byte(nil), blob...)
	blob[0] ^= 0xff
	if orig.Bytes()[0] == blob[0] {
		t.Fatal("SQLiteBlob() returned aliased internal buffer")
	}

	fromBlob, err := uuid.FromSQLiteBlob(blobCopy)
	if err != nil || fromBlob != orig {
		t.Fatalf("FromSQLiteBlob() = (%s, %v), want (%s, nil)", fromBlob, err, orig)
	}

	text, err := orig.SQLiteText()
	if err != nil || text != sampleV7Lower {
		t.Fatalf("SQLiteText() = (%q, %v), want (%q, nil)", text, err, sampleV7Lower)
	}
	fromText, err := uuid.FromSQLiteText(text)
	if err != nil || fromText != orig {
		t.Fatalf("FromSQLiteText() = (%s, %v), want (%s, nil)", fromText, err, orig)
	}

	// Nil and invalid byte slices.
	if _, err = uuid.Nil.SQLiteBlob(); !errors.Is(err, uuid.ErrNilUUID) {
		t.Fatalf("Nil.SQLiteBlob() err = %v, want ErrNilUUID", err)
	}
	if _, err = uuid.Nil.SQLiteText(); !errors.Is(err, uuid.ErrNilUUID) {
		t.Fatalf("Nil.SQLiteText() err = %v, want ErrNilUUID", err)
	}
	if _, err = uuid.FromBytes(make([]byte, 15)); !errors.Is(err, uuid.ErrInvalidUUID) {
		t.Fatalf("FromBytes(15) err = %v, want ErrInvalidUUID", err)
	}
	zeroBytes := make([]byte, 16)
	if id, errZero := uuid.FromBytes(zeroBytes); errZero != nil || !id.IsNil() {
		t.Fatalf("FromBytes(zero) = (%s, %v), want (Nil, nil)", id, errZero)
	}
	if _, err = uuid.FromBytesNonNil(zeroBytes); !errors.Is(err, uuid.ErrNilUUID) {
		t.Fatalf("FromBytesNonNil(zero) err = %v, want ErrNilUUID", err)
	}

	// MarshalBinary / UnmarshalBinary round-trip.
	rawBin, err := orig.MarshalBinary()
	if err != nil {
		t.Fatalf("MarshalBinary() unexpected error: %v", err)
	}
	var decoded uuid.UUID
	if err = decoded.UnmarshalBinary(rawBin); err != nil || decoded != orig {
		t.Fatalf("UnmarshalBinary() = (%s, %v), want (%s, nil)", decoded, err, orig)
	}
	if err = decoded.UnmarshalBinary(zeroBytes); !errors.Is(err, uuid.ErrNilUUID) {
		t.Fatalf("UnmarshalBinary(zero) err = %v, want ErrNilUUID", err)
	}
	if decoded != orig {
		t.Fatal("UnmarshalBinary mutated receiver on error")
	}
}

func TestUUIDSQLAndPgtypeRoundTrips(t *testing.T) {
	orig := uuid.MustParseNonNil(sampleV7Lower)

	// database/sql Value -> Scan across string, 36-byte TEXT, 16-byte BLOB, [16]byte.
	val, err := orig.Value()
	if err != nil {
		t.Fatalf("Value() unexpected err: %v", err)
	}
	strVal, ok := val.(string)
	if !ok || strVal != sampleV7Lower {
		t.Fatalf("Value() = %#v, want %q", val, sampleV7Lower)
	}
	if _, err = uuid.Nil.Value(); !errors.Is(err, uuid.ErrNilUUID) {
		t.Fatalf("Nil.Value() err = %v, want ErrNilUUID", err)
	}

	blob, err := orig.SQLiteBlob()
	if err != nil {
		t.Fatalf("SQLiteBlob() unexpected err: %v", err)
	}

	scanCases := []struct {
		name    string
		src     any
		wantErr error
	}{
		{name: "canonical lowercase string", src: sampleV7Lower},
		{name: "uppercase string", src: sampleV7Upper},
		{name: "36-byte sqlite text slice", src: []byte(sampleV7Lower)},
		{name: "16-byte sqlite blob slice", src: blob},
		{name: "16-byte array", src: orig.Bytes()},
		{name: "sql null rejected", src: nil, wantErr: uuid.ErrNilUUID},
		{name: "nil uuid string rejected", src: nilUUIDStr, wantErr: uuid.ErrNilUUID},
		{name: "nil 16-byte blob rejected", src: make([]byte, 16), wantErr: uuid.ErrNilUUID},
		{name: "malformed string rejected", src: "bad-uuid", wantErr: uuid.ErrInvalidUUID},
		{name: "wrong byte length rejected", src: []byte{1, 2, 3}, wantErr: uuid.ErrInvalidUUID},
		{name: "unsupported int type rejected", src: 42, wantErr: uuid.ErrInvalidUUID},
	}

	for _, tc := range scanCases {
		t.Run("Scan/"+tc.name, func(t *testing.T) {
			sentinel := uuid.Deterministic("preserve-on-error")
			dst := sentinel
			scanErr := dst.Scan(tc.src)
			if tc.wantErr != nil {
				if !errors.Is(scanErr, tc.wantErr) {
					t.Fatalf("Scan(%#v) err = %v, want %v", tc.src, scanErr, tc.wantErr)
				}
				if dst != sentinel {
					t.Fatal("Scan mutated receiver on error")
				}
				return
			}
			if scanErr != nil {
				t.Fatalf("Scan(%#v) unexpected err: %v", tc.src, scanErr)
			}
			if dst != orig {
				t.Fatalf("Scan(%#v) = %s, want %s", tc.src, dst, orig)
			}
		})
	}

	// pgx/v5 pgtype.UUIDCodec binary & text round-trip.
	m := pgtype.NewMap()
	for _, format := range []int16{pgtype.BinaryFormatCode, pgtype.TextFormatCode} {
		encoded, encErr := m.Encode(pgtype.UUIDOID, format, orig, nil)
		if encErr != nil {
			t.Fatalf("pgtype Encode(format=%d) err: %v", format, encErr)
		}
		var decoded uuid.UUID
		if decErr := m.Scan(pgtype.UUIDOID, format, encoded, &decoded); decErr != nil {
			t.Fatalf("pgtype Scan(format=%d) err: %v", format, decErr)
		}
		if decoded != orig {
			t.Fatalf("pgtype round-trip (format=%d) = %s, want %s", format, decoded, orig)
		}
	}

	// pgtype nil/invalid rejection.
	if pg := uuid.Nil.PgUUID(); pg.Valid {
		t.Fatal("Nil.PgUUID().Valid = true, want false")
	}
	if _, err = uuid.Nil.UUIDValue(); !errors.Is(err, uuid.ErrNilUUID) {
		t.Fatalf("Nil.UUIDValue() err = %v, want ErrNilUUID", err)
	}
	var dst uuid.UUID
	if err = dst.ScanUUID(pgtype.UUID{Valid: false}); !errors.Is(err, uuid.ErrNilUUID) {
		t.Fatalf("ScanUUID(invalid) err = %v, want ErrNilUUID", err)
	}
	if err = dst.ScanUUID(pgtype.UUID{Valid: true}); !errors.Is(err, uuid.ErrNilUUID) {
		t.Fatalf("ScanUUID(all-zero) err = %v, want ErrNilUUID", err)
	}
}

func TestUUIDJSONTextAndSlog(t *testing.T) {
	orig := uuid.MustParseNonNil(sampleV7Lower)

	type payload struct {
		ID       uuid.UUID `json:"id"`
		Optional uuid.UUID `json:"optional,omitzero"`
	}

	raw, err := json.Marshal(payload{ID: orig})
	if err != nil {
		t.Fatalf("json.Marshal unexpected err: %v", err)
	}
	wantJSON := `{"id":"` + sampleV7Lower + `"}`
	if string(raw) != wantJSON {
		t.Fatalf("json.Marshal = %s, want %s", raw, wantJSON)
	}

	var decoded payload
	if err = json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("json.Unmarshal unexpected err: %v", err)
	}
	if decoded.ID != orig || !decoded.Optional.IsNil() {
		t.Fatalf("json.Unmarshal = %+v, want ID=%s Optional=Nil", decoded, orig)
	}

	// Nil UUID cannot be marshaled directly.
	if _, err = json.Marshal(uuid.Nil); !errors.Is(err, uuid.ErrNilUUID) {
		t.Fatalf("json.Marshal(Nil) err = %v, want ErrNilUUID", err)
	}

	badJSONCases := []struct {
		name    string
		data    string
		wantErr error
	}{
		{name: "json null", data: `null`, wantErr: uuid.ErrNilUUID},
		{name: "nil uuid string", data: `"` + nilUUIDStr + `"`, wantErr: uuid.ErrNilUUID},
		{name: "malformed uuid", data: `"not-a-uuid"`, wantErr: uuid.ErrInvalidUUID},
		{name: "number instead of string", data: `12345`, wantErr: uuid.ErrInvalidUUID},
	}
	for _, tc := range badJSONCases {
		t.Run("UnmarshalJSON/"+tc.name, func(t *testing.T) {
			dst := orig
			unmarshalErr := json.Unmarshal([]byte(tc.data), &dst)
			if !errors.Is(unmarshalErr, tc.wantErr) {
				t.Fatalf("UnmarshalJSON(%s) err = %v, want %v", tc.data, unmarshalErr, tc.wantErr)
			}
			if dst != orig {
				t.Fatal("UnmarshalJSON mutated receiver on error")
			}
		})
	}

	// Map key marshaling exercises MarshalText / UnmarshalText.
	origMap := map[uuid.UUID]string{orig: "alice"}
	mapJSON, err := json.Marshal(origMap)
	if err != nil {
		t.Fatalf("json.Marshal(map) err: %v", err)
	}
	var decodedMap map[uuid.UUID]string
	if err = json.Unmarshal(mapJSON, &decodedMap); err != nil {
		t.Fatalf("json.Unmarshal(map) err: %v", err)
	}
	if decodedMap[orig] != "alice" {
		t.Fatalf("decodedMap = %+v, want key %s -> alice", decodedMap, orig)
	}

	// MarshalText / UnmarshalText error handling.
	if _, err = uuid.Nil.MarshalText(); !errors.Is(err, uuid.ErrNilUUID) {
		t.Fatalf("Nil.MarshalText() err = %v, want ErrNilUUID", err)
	}
	dstText := orig
	if err = dstText.UnmarshalText([]byte(nilUUIDStr)); !errors.Is(err, uuid.ErrNilUUID) {
		t.Fatalf("UnmarshalText(nil) err = %v, want ErrNilUUID", err)
	}
	if dstText != orig {
		t.Fatal("UnmarshalText mutated receiver on error")
	}

	// Nil pointer destination guards on UUID.
	var nilPtr *uuid.UUID
	assertNilPtrErrors(t, nilPtr)

	// slog.LogValuer emits canonical lowercase 36-char string.
	var logBuf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logBuf, nil))
	logger.InfoContext(t.Context(), "entity created", slog.Any("entity_id", orig))

	var record map[string]any
	if err = json.Unmarshal(logBuf.Bytes(), &record); err != nil {
		t.Fatalf("parse slog json: %v", err)
	}
	if got, ok := record["entity_id"].(string); !ok || got != sampleV7Lower {
		t.Fatalf("slog entity_id = %#v, want %q", record["entity_id"], sampleV7Lower)
	}
}

func TestNullUUIDRoundTrips(t *testing.T) {
	orig := uuid.MustParseNonNil(sampleV7Lower)

	valid, err := uuid.NullUUIDFrom(orig)
	if err != nil || !valid.Valid || valid.UUID != orig {
		t.Fatalf("NullUUIDFrom() = (%+v, %v)", valid, err)
	}
	if _, err = uuid.NullUUIDFrom(uuid.Nil); !errors.Is(err, uuid.ErrNilUUID) {
		t.Fatalf("NullUUIDFrom(Nil) err = %v, want ErrNilUUID", err)
	}
	if fromNilPtr, errPtr := uuid.NullUUIDFromPtr(nil); errPtr != nil || fromNilPtr.Valid {
		t.Fatalf("NullUUIDFromPtr(nil) = (%+v, %v), want invalid nil err", fromNilPtr, errPtr)
	}
	if fromValidPtr, errPtr := uuid.NullUUIDFromPtr(&orig); errPtr != nil || !fromValidPtr.Valid || fromValidPtr.UUID != orig {
		t.Fatalf("NullUUIDFromPtr(&orig) = (%+v, %v)", fromValidPtr, errPtr)
	}
	if !((uuid.NullUUID{}).IsZero()) || valid.IsZero() {
		t.Fatal("NullUUID.IsZero() mismatch")
	}
	if (uuid.NullUUID{}).String() != "" || valid.String() != sampleV7Lower {
		t.Fatalf("NullUUID.String() mismatch: empty=%q valid=%q", (uuid.NullUUID{}).String(), valid.String())
	}
	if (uuid.NullUUID{}).PgUUID().Valid || !valid.PgUUID().Valid || valid.PgUUID().Bytes != orig.Bytes() {
		t.Fatal("NullUUID.PgUUID() mismatch")
	}

	// SQL NULL round-trip.
	var n uuid.NullUUID
	if v, valErr := n.Value(); valErr != nil || v != nil {
		t.Fatalf("invalid NullUUID.Value() = (%v, %v), want (nil, nil)", v, valErr)
	}
	if err = n.Scan(sampleV7Lower); err != nil || !n.Valid || n.UUID != orig {
		t.Fatalf("NullUUID.Scan(valid) = (%+v, %v)", n, err)
	}
	if err = n.Scan(nil); err != nil || n.Valid {
		t.Fatalf("NullUUID.Scan(nil) = (%+v, %v), want invalid", n, err)
	}
	if err = n.Scan(nilUUIDStr); !errors.Is(err, uuid.ErrNilUUID) {
		t.Fatalf("NullUUID.Scan(nilUUIDStr) err = %v, want ErrNilUUID", err)
	}

	// pgtype.UUID NULL & valid round-trip.
	if pg, pgErr := n.UUIDValue(); pgErr != nil || pg.Valid {
		t.Fatalf("invalid NullUUID.UUIDValue() = (%+v, %v), want invalid", pg, pgErr)
	}
	if err = n.ScanUUID(orig.PgUUID()); err != nil || !n.Valid || n.UUID != orig {
		t.Fatalf("NullUUID.ScanUUID(valid) = (%+v, %v)", n, err)
	}
	if err = n.ScanUUID(pgtype.UUID{Valid: false}); err != nil || n.Valid {
		t.Fatalf("NullUUID.ScanUUID(invalid) = (%+v, %v), want invalid", n, err)
	}
	if err = n.ScanUUID(pgtype.UUID{Valid: true}); !errors.Is(err, uuid.ErrNilUUID) {
		t.Fatalf("NullUUID.ScanUUID(all-zero) err = %v, want ErrNilUUID", err)
	}
	// pgtype codec round-trip for valid and NULL NullUUID.
	pgMap := pgtype.NewMap()
	for _, format := range []int16{pgtype.BinaryFormatCode, pgtype.TextFormatCode} {
		encoded, encErr := pgMap.Encode(pgtype.UUIDOID, format, valid, nil)
		if encErr != nil {
			t.Fatalf("NullUUID pgtype Encode(format=%d) err: %v", format, encErr)
		}
		var out uuid.NullUUID
		if decErr := pgMap.Scan(pgtype.UUIDOID, format, encoded, &out); decErr != nil || !out.Valid || out.UUID != orig {
			t.Fatalf("NullUUID pgtype Scan(format=%d) = (%+v, %v)", format, out, decErr)
		}
	}
	// Valid == true paired with Nil UUID must fail fast.
	corrupt := uuid.NullUUID{UUID: uuid.Nil, Valid: true}
	if _, err = corrupt.Value(); !errors.Is(err, uuid.ErrNilUUID) {
		t.Fatalf("corrupt NullUUID.Value() err = %v, want ErrNilUUID", err)
	}
	if _, err = corrupt.UUIDValue(); !errors.Is(err, uuid.ErrNilUUID) {
		t.Fatalf("corrupt NullUUID.UUIDValue() err = %v, want ErrNilUUID", err)
	}
	if _, err = json.Marshal(corrupt); !errors.Is(err, uuid.ErrNilUUID) {
		t.Fatalf("json.Marshal(corrupt NullUUID) err = %v, want ErrNilUUID", err)
	}

	// JSON null & valid round-trip.
	rawNull, err := json.Marshal(uuid.NullUUID{})
	if err != nil || string(rawNull) != "null" {
		t.Fatalf("json.Marshal(empty NullUUID) = (%s, %v), want (null, nil)", rawNull, err)
	}
	var decoded uuid.NullUUID
	if err = json.Unmarshal([]byte(`"`+sampleV7Lower+`"`), &decoded); err != nil || !decoded.Valid || decoded.UUID != orig {
		t.Fatalf("json.Unmarshal(valid NullUUID) = (%+v, %v)", decoded, err)
	}
	if err = json.Unmarshal([]byte(`null`), &decoded); err != nil || decoded.Valid {
		t.Fatalf("json.Unmarshal(null NullUUID) = (%+v, %v)", decoded, err)
	}
	if err = json.Unmarshal([]byte(`"`+nilUUIDStr+`"`), &decoded); !errors.Is(err, uuid.ErrNilUUID) {
		t.Fatalf("json.Unmarshal(nil uuid NullUUID) err = %v, want ErrNilUUID", err)
	}

	// Text round-trip.
	if txt, txtErr := (uuid.NullUUID{}).MarshalText(); txtErr != nil || len(txt) != 0 {
		t.Fatalf("empty NullUUID.MarshalText() = (%q, %v)", txt, txtErr)
	}
	if txt, txtErr := valid.MarshalText(); txtErr != nil || string(txt) != sampleV7Lower {
		t.Fatalf("valid NullUUID.MarshalText() = (%q, %v)", txt, txtErr)
	}
	if err = decoded.UnmarshalText([]byte(sampleV7Lower)); err != nil || !decoded.Valid || decoded.UUID != orig {
		t.Fatalf("NullUUID.UnmarshalText(valid) = (%+v, %v)", decoded, err)
	}
	if err = decoded.UnmarshalText(nil); err != nil || decoded.Valid {
		t.Fatalf("NullUUID.UnmarshalText(empty) = (%+v, %v)", decoded, err)
	}
	if err = decoded.UnmarshalText([]byte(nilUUIDStr)); !errors.Is(err, uuid.ErrNilUUID) {
		t.Fatalf("NullUUID.UnmarshalText(nil uuid) err = %v, want ErrNilUUID", err)
	}

	// Nil pointer destination guards on NullUUID exercised via standard interfaces.
	var (
		nilScanner   sql.Scanner              = (*uuid.NullUUID)(nil)
		nilPGScanner pgtype.UUIDScanner       = (*uuid.NullUUID)(nil)
		nilTextUnm   encoding.TextUnmarshaler = (*uuid.NullUUID)(nil)
		nilJSONUnm   json.Unmarshaler         = (*uuid.NullUUID)(nil)
	)
	if err = nilScanner.Scan(sampleV7Lower); !errors.Is(err, uuid.ErrInvalidUUID) {
		t.Fatalf("nil NullUUID.Scan err = %v, want ErrInvalidUUID", err)
	}
	if err = nilPGScanner.ScanUUID(orig.PgUUID()); !errors.Is(err, uuid.ErrInvalidUUID) {
		t.Fatalf("nil NullUUID.ScanUUID err = %v, want ErrInvalidUUID", err)
	}
	if err = nilTextUnm.UnmarshalText([]byte(sampleV7Lower)); !errors.Is(err, uuid.ErrInvalidUUID) {
		t.Fatalf("nil NullUUID.UnmarshalText err = %v, want ErrInvalidUUID", err)
	}
	if err = nilJSONUnm.UnmarshalJSON([]byte(`"` + sampleV7Lower + `"`)); !errors.Is(err, uuid.ErrInvalidUUID) {
		t.Fatalf("nil NullUUID.UnmarshalJSON err = %v, want ErrInvalidUUID", err)
	}

	// slog output for valid and null NullUUID.
	var logBuf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logBuf, nil))
	logger.InfoContext(t.Context(), "founder lineage",
		slog.Any("mother_id", uuid.NullUUID{}),
		slog.Any("character_id", valid),
	)
	var rec map[string]any
	if err = json.Unmarshal(logBuf.Bytes(), &rec); err != nil {
		t.Fatalf("parse slog json: %v", err)
	}
	if rec["mother_id"] != nil {
		t.Fatalf("slog mother_id = %#v, want nil", rec["mother_id"])
	}
	if rec["character_id"] != sampleV7Lower {
		t.Fatalf("slog character_id = %#v, want %q", rec["character_id"], sampleV7Lower)
	}
}

func expectPanic(t *testing.T, label string, fn func()) {
	t.Helper()
	defer func() {
		if r := recover(); r == nil {
			t.Fatalf("%s: expected panic, but did not panic", label)
		}
	}()
	fn()
}

func BenchmarkNewV7(b *testing.B) {
	for b.Loop() {
		if _, err := uuid.NewV7(); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkParseNonNil(b *testing.B) {
	for b.Loop() {
		if _, err := uuid.ParseNonNil(sampleV7Lower); err != nil {
			b.Fatal(err)
		}
	}
}
