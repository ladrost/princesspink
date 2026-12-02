// SPDX-License-Identifier: BSD-3-Clause

package uuid

import (
	"fmt"
	"strings"
)

const (
	eggReservePrefix  = "egg_reserve_"
	ejaculationPrefix = "ejaculation_"
	sqliteSuffix      = ".sqlite"
)

// EggReserveID constrains the identifier types accepted by [EggReserveFilename]:
// a typed [CharacterID], a general [UUID], or a raw string parsed strictly via
// [ParseNonNil]. Unrelated domain IDs such as [UserID] or [GroupID] are rejected
// at compile time.
type EggReserveID interface {
	string | UUID | CharacterID
}

// EjaculationID constrains the identifier types accepted by [EjaculationFilename]:
// an event [UUID] or a raw string parsed strictly via [ParseNonNil]. Unrelated
// domain IDs such as [CharacterID] or [UserID] are rejected at compile time.
type EjaculationID interface {
	string | UUID
}

// EggReserveFilename formats the canonical SQLite filename
// "egg_reserve_<uuid>.sqlite" for a female character's egg-reserve artifact
// (ADR-0007, Concept §5.2).
//
// It strictly validates that characterID is a non-nil RFC 9562 UUID and always
// formats the identifier as canonical lowercase hex with hyphens, preventing
// path traversal (/, \, .., NUL bytes, or untrusted suffixes) from reaching
// filesystem paths or Azure Blob Storage keys. It returns an error wrapping
// [ErrNilUUID] for nil identifiers and [ErrInvalidUUID] for malformed strings.
func EggReserveFilename[T EggReserveID](characterID T) (string, error) {
	var id UUID
	switch v := any(characterID).(type) {
	case CharacterID:
		id = v.UUID()
		if err := id.Validate(); err != nil {
			return "", fmt.Errorf("egg reserve filename: %w", err)
		}
	case UUID:
		id = v
		if err := id.Validate(); err != nil {
			return "", fmt.Errorf("egg reserve filename: %w", err)
		}
	case string:
		parsed, err := ParseNonNil(v)
		if err != nil {
			return "", fmt.Errorf("egg reserve filename: %w", err)
		}
		id = parsed
	default:
		return "", fmt.Errorf("egg reserve filename: %w", ErrInvalidUUID)
	}
	return eggReservePrefix + id.String() + sqliteSuffix, nil
}

// EjaculationFilename formats the canonical SQLite filename
// "ejaculation_<uuid>.sqlite" for a per-ejaculation sperm-cohort artifact
// (ADR-0007, Concept §5.2).
//
// It strictly validates that eventID is a non-nil RFC 9562 UUID and always
// formats the identifier as canonical lowercase hex with hyphens, preventing
// path traversal (/, \, .., NUL bytes, or untrusted suffixes) from reaching
// filesystem paths or Azure Blob Storage keys. It returns an error wrapping
// [ErrNilUUID] for nil identifiers and [ErrInvalidUUID] for malformed strings.
func EjaculationFilename[T EjaculationID](eventID T) (string, error) {
	var id UUID
	switch v := any(eventID).(type) {
	case UUID:
		id = v
		if err := id.Validate(); err != nil {
			return "", fmt.Errorf("ejaculation filename: %w", err)
		}
	case string:
		parsed, err := ParseNonNil(v)
		if err != nil {
			return "", fmt.Errorf("ejaculation filename: %w", err)
		}
		id = parsed
	default:
		return "", fmt.Errorf("ejaculation filename: %w", ErrInvalidUUID)
	}
	return ejaculationPrefix + id.String() + sqliteSuffix, nil
}

// ParseEggReserveFilename strictly validates a canonical base filename of the
// form "egg_reserve_<lowercase-uuid>.sqlite" and returns the embedded
// [CharacterID].
//
// Any directory separator, parent-directory reference, uppercase hex digit,
// unexpected prefix or suffix, malformed UUID, or nil UUID is rejected with an
// error wrapping [ErrInvalidArtifactFilename] (and [ErrNilUUID] or
// [ErrInvalidUUID] as applicable).
func ParseEggReserveFilename(filename string) (CharacterID, error) {
	id, err := parseArtifactFilename(filename, eggReservePrefix)
	if err != nil {
		return CharacterID{}, fmt.Errorf("parse egg reserve filename: %w", err)
	}
	return CharacterID{id: id}, nil
}

// ParseEjaculationFilename strictly validates a canonical base filename of the
// form "ejaculation_<lowercase-uuid>.sqlite" and returns the embedded event
// [UUID].
//
// Any directory separator, parent-directory reference, uppercase hex digit,
// unexpected prefix or suffix, malformed UUID, or nil UUID is rejected with an
// error wrapping [ErrInvalidArtifactFilename] (and [ErrNilUUID] or
// [ErrInvalidUUID] as applicable).
func ParseEjaculationFilename(filename string) (UUID, error) {
	id, err := parseArtifactFilename(filename, ejaculationPrefix)
	if err != nil {
		return Nil, fmt.Errorf("parse ejaculation filename: %w", err)
	}
	return id, nil
}

// Enforces strict canonical base-filename syntax so case-sensitive Linux
// filesystems and Azure Blob Storage keys observe a 1:1 bijection with
// validated lowercase RFC 9562 UUIDs.
func parseArtifactFilename(filename, prefix string) (UUID, error) {
	if strings.ContainsAny(filename, "/\\\x00") || strings.Contains(filename, "..") {
		return Nil, fmt.Errorf("%w: unsafe path characters", ErrInvalidArtifactFilename)
	}
	expectedLen := len(prefix) + canonicalStringLen + len(sqliteSuffix)
	if len(filename) != expectedLen {
		return Nil, fmt.Errorf("%w: length %d, expected %d", ErrInvalidArtifactFilename, len(filename), expectedLen)
	}
	if !strings.HasPrefix(filename, prefix) || !strings.HasSuffix(filename, sqliteSuffix) {
		return Nil, fmt.Errorf("%w: prefix or suffix mismatch", ErrInvalidArtifactFilename)
	}
	rawUUID := filename[len(prefix) : len(filename)-len(sqliteSuffix)]
	for i := range len(rawUUID) {
		if i == 8 || i == 13 || i == 18 || i == 23 {
			continue
		}
		if !isLowerASCIIHex(rawUUID[i]) {
			return Nil, fmt.Errorf("%w: %w: non-lowercase hex at index %d", ErrInvalidArtifactFilename, ErrInvalidUUID, i)
		}
	}
	id, err := ParseNonNil(rawUUID)
	if err != nil {
		return Nil, fmt.Errorf("%w: %w", ErrInvalidArtifactFilename, err)
	}
	return id, nil
}
