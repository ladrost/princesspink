// SPDX-License-Identifier: BSD-3-Clause

package crypto

import (
	"fmt"
	"strconv"
	"strings"
)

// AAD represents the canonical structured Associated Data bound into every
// ppenc1 AEAD encryption and decryption operation (ADR-0024 §3.2).
//
// Binding schema, table, column, row primary key, key version, and optional
// JSON pointer or sub-scope coordinates prevents ciphertext transplantation
// attacks across rows, columns, tables, characters, or JSONB fields.
//
// Construct values via [ColumnAAD], [ScopedColumnAAD], [JSONFieldAAD], or
// [SQLiteCellAAD].
type AAD struct {
	// Schema is the PostgreSQL schema name (for example "user_admin") or
	// "sqlite.<artifact_kind>" for SQLite gamete artifacts.
	Schema string

	// Table is the database table name (for example "users" or "egg_cells").
	Table string

	// Column is the encrypted column name (for example "email_enc").
	Column string

	// PrimaryKey is the canonical row primary key (typically a lowercase RFC
	// 9562 UUIDv7 string) or the SQLite artifact entity UUID.
	PrimaryKey string

	// JSONPointer is the canonical RFC 6901 JSON Pointer (for example
	// "/gm_private_notes") when sealing a Tier 3 JSONB field. Empty for whole
	// column encryption.
	JSONPointer string

	// SubScope optionally narrows HKDF subkey derivation and AAD binding to a
	// finer isolation domain (such as a chat channel_id or SQLite cell_id).
	SubScope string

	// Extra optionally appends additional immutable binding components (for
	// example sender_user_id on chat.messages.body_enc) separated by '|'.
	Extra []string
}

// ColumnAAD builds canonical column-level associated data formatted as
// "<schema>.<table>.<column>|<primaryKey>|<key_version>" (ADR-0024 §3.2).
func ColumnAAD(schema, table, column, primaryKey string) AAD {
	return AAD{
		Schema:     schema,
		Table:      table,
		Column:     column,
		PrimaryKey: primaryKey,
	}
}

// ScopedColumnAAD builds column-level associated data with an additional
// isolation sub-scope (such as a chat channel UUID) bound into both the
// HKDF-SHA-384 subkey info and the AEAD associated data, plus optional extra
// binding fields (such as sender_user_id).
func ScopedColumnAAD(schema, table, column, primaryKey, subScope string, extra ...string) AAD {
	extraCopy := make([]string, len(extra))
	copy(extraCopy, extra)
	return AAD{
		Schema:     schema,
		Table:      table,
		Column:     column,
		PrimaryKey: primaryKey,
		SubScope:   subScope,
		Extra:      extraCopy,
	}
}

// JSONFieldAAD builds Tier 3 JSONB field-level associated data formatted as
// "<schema>.<table>.<column>|<primaryKey>|<jsonPointer>|<key_version>"
// (ADR-0024 §3.2).
func JSONFieldAAD(schema, table, column, primaryKey, jsonPointer string) AAD {
	return AAD{
		Schema:      schema,
		Table:       table,
		Column:      column,
		PrimaryKey:  primaryKey,
		JSONPointer: jsonPointer,
	}
}

// SQLiteCellAAD builds column-level associated data for encrypted SQLite gamete
// cells formatted as
// "sqlite.<artifactKind>.<table>.<column>|<entityUUID>|<cellID>|<key_version>"
// (ADR-0024 §3.2).
func SQLiteCellAAD(artifactKind, table, column, entityUUID, cellID string) AAD {
	return AAD{
		Schema:     "sqlite." + artifactKind,
		Table:      table,
		Column:     column,
		PrimaryKey: entityUUID,
		SubScope:   cellID,
	}
}

// WithJSONPointer returns a copy of a with JSONPointer set to ptr.
func (a AAD) WithJSONPointer(ptr string) AAD {
	out := a
	if len(a.Extra) > 0 {
		out.Extra = make([]string, len(a.Extra))
		copy(out.Extra, a.Extra)
	}
	out.JSONPointer = ptr
	return out
}

// Validate checks that all required AAD coordinates are present and free of
// forbidden delimiters ('|') and ASCII control characters that could enable
// cross-field AAD boundary confusion.
func (a AAD) Validate() error {
	if err := validateSchemaIdent(a.Schema); err != nil {
		return fmt.Errorf("invalid aad schema: %w", err)
	}
	if err := validateSimpleIdent("table", a.Table); err != nil {
		return err
	}
	if err := validateSimpleIdent("column", a.Column); err != nil {
		return err
	}
	if err := validateAADValue("primary_key", a.PrimaryKey); err != nil {
		return err
	}
	if a.JSONPointer != "" {
		if err := validateAADValue("json_pointer", a.JSONPointer); err != nil {
			return err
		}
	}
	if a.SubScope != "" {
		if err := validateAADValue("sub_scope", a.SubScope); err != nil {
			return err
		}
	}
	for i, ex := range a.Extra {
		if err := validateAADValue("extra["+strconv.Itoa(i)+"]", ex); err != nil {
			return err
		}
	}
	return nil
}

// Format encodes a with keyVersion into its canonical pipe-delimited byte
// representation suitable for AEAD authentication (ADR-0024 §3.2).
//
// Canonical layouts:
//   - Column: "<schema>.<table>.<column>|<pk>|<key_version>"
//   - JSONB field: "<schema>.<table>.<column>|<pk>|<json_pointer>|<key_version>"
//   - Scoped / SQLite cell: "<schema>.<table>.<column>|<pk>|<sub_scope>[|<json_pointer>][|<extra>...]|<key_version>"
func (a AAD) Format(keyVersion uint16) ([]byte, error) {
	if keyVersion == 0 {
		return nil, fmt.Errorf("aad key version must be >= 1: %w", ErrInvalidAAD)
	}
	if err := a.Validate(); err != nil {
		return nil, err
	}

	var b strings.Builder
	b.Grow(len(a.Schema) + len(a.Table) + len(a.Column) + len(a.PrimaryKey) + len(a.SubScope) + len(a.JSONPointer) + 24)
	b.WriteString(a.Schema)
	b.WriteByte('.')
	b.WriteString(a.Table)
	b.WriteByte('.')
	b.WriteString(a.Column)
	b.WriteByte('|')
	b.WriteString(a.PrimaryKey)
	if a.SubScope != "" {
		b.WriteByte('|')
		b.WriteString(a.SubScope)
	}
	if a.JSONPointer != "" {
		b.WriteByte('|')
		b.WriteString(a.JSONPointer)
	}
	for _, ex := range a.Extra {
		b.WriteByte('|')
		b.WriteString(ex)
	}
	b.WriteByte('|')
	b.WriteString(strconv.FormatUint(uint64(keyVersion), 10))
	return []byte(b.String()), nil
}

// HKDFInfo returns the canonical HKDF-SHA-384 domain-separation info label for
// deriving this AAD's column or scoped encryption subkey (ADR-0024 §3.1).
func (a AAD) HKDFInfo() (string, error) {
	if err := a.Validate(); err != nil {
		return "", err
	}
	// SQLite cell subkeys are scoped per column/table/artifact kind (cell_id is
	// bound into AEAD AAD rather than forcing per-row HKDF derivation on
	// million-cell cohorts), whereas PostgreSQL scoped columns such as
	// chat.messages.body_enc bind SubScope (channel_id) directly into HKDF info.
	base := hkdfPrefixEnc + a.Schema + ":" + a.Table + ":" + a.Column
	if a.SubScope != "" && !strings.HasPrefix(a.Schema, "sqlite.") {
		return base + "|" + a.SubScope, nil
	}
	return base, nil
}

func validateSchemaIdent(s string) error {
	if s == "" {
		return fmt.Errorf("schema must not be empty: %w", ErrInvalidAAD)
	}
	if strings.HasPrefix(s, "sqlite.") {
		kind := strings.TrimPrefix(s, "sqlite.")
		return validateSimpleIdent("artifact_kind", kind)
	}
	return validateSimpleIdent("schema", s)
}

func validateSimpleIdent(field, s string) error {
	if s == "" {
		return fmt.Errorf("%s must not be empty: %w", field, ErrInvalidAAD)
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		isValid := (c >= 'a' && c <= 'z') ||
			(c >= 'A' && c <= 'Z') ||
			(c >= '0' && c <= '9') ||
			c == '_' || c == '-'
		if !isValid {
			return fmt.Errorf("%s contains invalid character %q: %w", field, c, ErrInvalidAAD)
		}
	}
	return nil
}

func validateAADValue(field, s string) error {
	if s == "" {
		return fmt.Errorf("%s must not be empty: %w", field, ErrInvalidAAD)
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == '|' || c < 0x20 || c == 0x7f {
			return fmt.Errorf("%s contains forbidden character %q: %w", field, c, ErrInvalidAAD)
		}
	}
	return nil
}
