// SPDX-License-Identifier: BSD-3-Clause

package uuid_test

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ladrost/princesspink/libs/uuid"
)

func TestEggReserveFilename(t *testing.T) {
	charID := uuid.MustParseCharacterID(sampleV7Lower)
	rawUUID := uuid.MustParseNonNil(sampleV7Lower)
	want := "egg_reserve_" + sampleV7Lower + ".sqlite"

	t.Run("typed CharacterID", func(t *testing.T) {
		got, err := uuid.EggReserveFilename(charID)
		if err != nil {
			t.Fatalf("EggReserveFilename(CharacterID) err: %v", err)
		}
		assertSafeArtifactFilename(t, got, want)
	})

	t.Run("typed UUID", func(t *testing.T) {
		got, err := uuid.EggReserveFilename(rawUUID)
		if err != nil {
			t.Fatalf("EggReserveFilename(UUID) err: %v", err)
		}
		assertSafeArtifactFilename(t, got, want)
	})

	t.Run("nil CharacterID rejected", func(t *testing.T) {
		if _, err := uuid.EggReserveFilename(uuid.CharacterID{}); !errors.Is(err, uuid.ErrNilUUID) {
			t.Fatalf("EggReserveFilename(zero CharacterID) err = %v, want ErrNilUUID", err)
		}
	})

	t.Run("nil UUID rejected", func(t *testing.T) {
		if _, err := uuid.EggReserveFilename(uuid.Nil); !errors.Is(err, uuid.ErrNilUUID) {
			t.Fatalf("EggReserveFilename(Nil) err = %v, want ErrNilUUID", err)
		}
	})

	stringCases := []struct {
		name    string
		input   string
		want    string
		wantErr error
	}{
		{name: "valid lowercase", input: sampleV7Lower, want: want},
		{name: "valid uppercase normalized", input: sampleV7Upper, want: want},
		{name: "nil uuid rejected", input: nilUUIDStr, wantErr: uuid.ErrNilUUID},
		{name: "empty rejected", input: "", wantErr: uuid.ErrInvalidUUID},
		{name: "relative parent traversal", input: "../../etc/passwd", wantErr: uuid.ErrInvalidUUID},
		{name: "absolute unix path", input: "/etc/passwd", wantErr: uuid.ErrInvalidUUID},
		{name: "windows separator traversal", input: `..\..\windows\system32`, wantErr: uuid.ErrInvalidUUID},
		{name: "slash wrapped 38-char uuid trap", input: "/" + sampleV7Lower + "/", wantErr: uuid.ErrInvalidUUID},
		{name: "uuid prefix with path traversal suffix", input: sampleV7Lower + "/../../secret", wantErr: uuid.ErrInvalidUUID},
		{name: "path traversal prefix with uuid", input: "../" + sampleV7Lower, wantErr: uuid.ErrInvalidUUID},
		{name: "nul byte injection", input: sampleV7Lower + "\x00.sqlite", wantErr: uuid.ErrInvalidUUID},
		{name: "url encoded traversal", input: "%2e%2e%2f" + sampleV7Lower, wantErr: uuid.ErrInvalidUUID},
		{name: "already formatted filename rejected as id", input: want, wantErr: uuid.ErrInvalidUUID},
		{name: "braces rejected", input: "{" + sampleV7Lower + "}", wantErr: uuid.ErrInvalidUUID},
		{name: "urn prefix rejected", input: "urn:uuid:" + sampleV7Lower, wantErr: uuid.ErrInvalidUUID},
		{name: "newline injection", input: sampleV7Lower + "\n", wantErr: uuid.ErrInvalidUUID},
	}

	for _, tc := range stringCases {
		t.Run("string/"+tc.name, func(t *testing.T) {
			got, err := uuid.EggReserveFilename(tc.input)
			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("EggReserveFilename(%q) err = %v, want %v", tc.input, err, tc.wantErr)
				}
				if got != "" {
					t.Fatalf("EggReserveFilename(%q) returned non-empty %q on error", tc.input, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("EggReserveFilename(%q) unexpected err: %v", tc.input, err)
			}
			assertSafeArtifactFilename(t, got, tc.want)
		})
	}
}

func TestEjaculationFilename(t *testing.T) {
	eventID := uuid.MustParseNonNil(sampleV7Lower)
	want := "ejaculation_" + sampleV7Lower + ".sqlite"

	t.Run("typed UUID", func(t *testing.T) {
		got, err := uuid.EjaculationFilename(eventID)
		if err != nil {
			t.Fatalf("EjaculationFilename(UUID) err: %v", err)
		}
		assertSafeArtifactFilename(t, got, want)
	})

	t.Run("nil UUID rejected", func(t *testing.T) {
		if _, err := uuid.EjaculationFilename(uuid.Nil); !errors.Is(err, uuid.ErrNilUUID) {
			t.Fatalf("EjaculationFilename(Nil) err = %v, want ErrNilUUID", err)
		}
	})

	stringCases := []struct {
		name    string
		input   string
		want    string
		wantErr error
	}{
		{name: "valid lowercase", input: sampleV7Lower, want: want},
		{name: "valid uppercase normalized", input: sampleV7Upper, want: want},
		{name: "nil uuid rejected", input: nilUUIDStr, wantErr: uuid.ErrNilUUID},
		{name: "parent traversal", input: "../ejaculation_evil", wantErr: uuid.ErrInvalidUUID},
		{name: "slash wrapped 38-char uuid trap", input: "/" + sampleV7Lower + "/", wantErr: uuid.ErrInvalidUUID},
		{name: "backslash traversal", input: sampleV7Lower + `\..\x`, wantErr: uuid.ErrInvalidUUID},
		{name: "nul byte injection", input: sampleV7Lower + "\x00", wantErr: uuid.ErrInvalidUUID},
		{name: "already formatted filename rejected", input: want, wantErr: uuid.ErrInvalidUUID},
	}

	for _, tc := range stringCases {
		t.Run("string/"+tc.name, func(t *testing.T) {
			got, err := uuid.EjaculationFilename(tc.input)
			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("EjaculationFilename(%q) err = %v, want %v", tc.input, err, tc.wantErr)
				}
				if got != "" {
					t.Fatalf("EjaculationFilename(%q) returned non-empty %q on error", tc.input, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("EjaculationFilename(%q) unexpected err: %v", tc.input, err)
			}
			assertSafeArtifactFilename(t, got, tc.want)
		})
	}
}

func TestParseArtifactFilenames(t *testing.T) {
	wantCharID := uuid.MustParseCharacterID(sampleV7Lower)
	wantEventID := uuid.MustParseNonNil(sampleV7Lower)

	eggName, err := uuid.EggReserveFilename(wantCharID)
	if err != nil {
		t.Fatalf("EggReserveFilename err: %v", err)
	}
	gotCharID, err := uuid.ParseEggReserveFilename(eggName)
	if err != nil || gotCharID != wantCharID {
		t.Fatalf("ParseEggReserveFilename(%q) = (%s, %v), want (%s, nil)", eggName, gotCharID, err, wantCharID)
	}

	ejacName, err := uuid.EjaculationFilename(wantEventID)
	if err != nil {
		t.Fatalf("EjaculationFilename err: %v", err)
	}
	gotEventID, err := uuid.ParseEjaculationFilename(ejacName)
	if err != nil || gotEventID != wantEventID {
		t.Fatalf("ParseEjaculationFilename(%q) = (%s, %v), want (%s, nil)", ejacName, gotEventID, err, wantEventID)
	}

	invalidEggCases := []struct {
		name    string
		input   string
		wantErr error
	}{
		{name: "path prefix traversal", input: "../" + eggName, wantErr: uuid.ErrInvalidArtifactFilename},
		{name: "nested directory path", input: "dir/" + eggName, wantErr: uuid.ErrInvalidArtifactFilename},
		{name: "windows path separator", input: `dir\` + eggName, wantErr: uuid.ErrInvalidArtifactFilename},
		{name: "nul byte", input: eggName + "\x00", wantErr: uuid.ErrInvalidArtifactFilename},
		{name: "uppercase hex rejected", input: "egg_reserve_" + sampleV7Upper + ".sqlite", wantErr: uuid.ErrInvalidArtifactFilename},
		{name: "wrong prefix ejaculation", input: ejacName, wantErr: uuid.ErrInvalidArtifactFilename},
		{name: "wrong suffix", input: "egg_reserve_" + sampleV7Lower + ".db", wantErr: uuid.ErrInvalidArtifactFilename},
		{name: "nil uuid rejected", input: "egg_reserve_" + nilUUIDStr + ".sqlite", wantErr: uuid.ErrNilUUID},
		{name: "bad hyphen", input: "egg_reserve_0193a8b2_c4d5-7e6f-8a9b-0c1d2e3f4a5b.sqlite", wantErr: uuid.ErrInvalidUUID},
	}

	for _, tc := range invalidEggCases {
		t.Run("ParseEggReserveFilename/"+tc.name, func(t *testing.T) {
			if _, parseErr := uuid.ParseEggReserveFilename(tc.input); !errors.Is(parseErr, tc.wantErr) {
				t.Fatalf("ParseEggReserveFilename(%q) err = %v, want %v", tc.input, parseErr, tc.wantErr)
			}
		})
	}

	invalidEjacCases := []struct {
		name    string
		input   string
		wantErr error
	}{
		{name: "path traversal", input: "../../" + ejacName, wantErr: uuid.ErrInvalidArtifactFilename},
		{name: "uppercase hex rejected", input: "ejaculation_" + sampleV7Upper + ".sqlite", wantErr: uuid.ErrInvalidArtifactFilename},
		{name: "wrong prefix egg_reserve", input: eggName, wantErr: uuid.ErrInvalidArtifactFilename},
		{name: "nil uuid rejected", input: "ejaculation_" + nilUUIDStr + ".sqlite", wantErr: uuid.ErrNilUUID},
	}

	for _, tc := range invalidEjacCases {
		t.Run("ParseEjaculationFilename/"+tc.name, func(t *testing.T) {
			if _, parseErr := uuid.ParseEjaculationFilename(tc.input); !errors.Is(parseErr, tc.wantErr) {
				t.Fatalf("ParseEjaculationFilename(%q) err = %v, want %v", tc.input, parseErr, tc.wantErr)
			}
		})
	}
}

func assertSafeArtifactFilename(t *testing.T, got, want string) {
	t.Helper()
	if got != want {
		t.Fatalf("filename = %q, want %q", got, want)
	}
	if filepath.Base(got) != got {
		t.Fatalf("filename %q is not a clean base filename", got)
	}
	if strings.ContainsAny(got, "/\\\x00") || strings.Contains(got, "..") {
		t.Fatalf("filename %q contains unsafe path characters", got)
	}
}
