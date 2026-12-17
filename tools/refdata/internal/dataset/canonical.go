// SPDX-License-Identifier: BSD-3-Clause

package dataset

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
)

const canonicalDomainTag = "princesspink:sqlite-canonical-tables:v1"

// CanonicalContentBytes produces a deterministic, unambiguous length-prefixed
// serialization of every non-metadata table schema, index definition, and row
// inside db so SHA-384 + ML-DSA-65 verification fails on any logical DDL or row
// modification.
func CanonicalContentBytes(ctx context.Context, db *sql.DB) ([]byte, error) {
	if db == nil {
		return nil, fmt.Errorf("sqlite db is nil: %w", ErrVerificationFailed)
	}

	var buf bytes.Buffer
	appendLenPrefixedString(&buf, canonicalDomainTag)

	rows, err := db.QueryContext(ctx, `
		SELECT type, name, COALESCE(sql, '')
		FROM sqlite_master
		WHERE name NOT LIKE 'sqlite_%'
		  AND name <> 'dataset_metadata'
		  AND COALESCE(tbl_name, '') <> 'dataset_metadata'
		ORDER BY type ASC, name ASC
	`)
	if err != nil {
		return nil, fmt.Errorf("query sqlite_master: %w", err)
	}

	objects, err := readMasterObjects(rows)
	if err != nil {
		return nil, err
	}

	appendUint32(&buf, len(objects))
	var tableNames []string
	for _, obj := range objects {
		appendLenPrefixedString(&buf, obj.objType)
		appendLenPrefixedString(&buf, obj.name)
		appendLenPrefixedString(&buf, obj.ddl)
		if obj.objType == "table" {
			tableNames = append(tableNames, obj.name)
		}
	}

	for _, tableName := range tableNames {
		if err := serializeTableRows(ctx, db, &buf, tableName); err != nil {
			return nil, err
		}
	}
	return buf.Bytes(), nil
}

type masterObject struct {
	objType string
	name    string
	ddl     string
}

func readMasterObjects(rows *sql.Rows) (objects []masterObject, retErr error) {
	defer func() {
		if closeErr := rows.Close(); closeErr != nil {
			retErr = errors.Join(retErr, fmt.Errorf("close sqlite_master rows: %w", closeErr))
		}
	}()

	for rows.Next() {
		var obj masterObject
		if err := rows.Scan(&obj.objType, &obj.name, &obj.ddl); err != nil {
			return nil, fmt.Errorf("scan sqlite_master: %w", err)
		}
		if !isSafeSQLIdentifier(obj.name) {
			return nil, fmt.Errorf("unsafe sqlite object identifier %q: %w", obj.name, ErrVerificationFailed)
		}
		objects = append(objects, obj)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate sqlite_master: %w", err)
	}
	return objects, nil
}

func serializeTableRows(ctx context.Context, db *sql.DB, buf *bytes.Buffer, tableName string) error {
	cols, pkCols, err := inspectTableColumns(ctx, db, tableName)
	if err != nil {
		return err
	}
	if len(cols) == 0 {
		return fmt.Errorf("table %q has zero columns: %w", tableName, ErrVerificationFailed)
	}

	appendLenPrefixedString(buf, tableName)
	appendUint32(buf, len(cols))
	for _, c := range cols {
		appendLenPrefixedString(buf, c)
	}

	orderCols := pkCols
	if len(orderCols) == 0 {
		orderCols = cols
	}

	query := buildOrderedSelectSQL(tableName, cols, orderCols)
	rows, err := db.QueryContext(ctx, query)
	if err != nil {
		return fmt.Errorf("query canonical rows from %q: %w", tableName, err)
	}

	return serializeRowsFromCursor(rows, buf, tableName, len(cols))
}

func serializeRowsFromCursor(rows *sql.Rows, buf *bytes.Buffer, tableName string, colCount int) (retErr error) {
	defer func() {
		if closeErr := rows.Close(); closeErr != nil {
			retErr = errors.Join(retErr, fmt.Errorf("close rows from %q: %w", tableName, closeErr))
		}
	}()

	values := make([]any, colCount)
	scanTargets := make([]any, colCount)
	for i := range values {
		scanTargets[i] = &values[i]
	}

	var rowCount int
	for rows.Next() {
		if err := rows.Scan(scanTargets...); err != nil {
			return fmt.Errorf("scan row from %q: %w", tableName, err)
		}
		rowCount++
		for _, v := range values {
			if err := appendSQLiteValue(buf, v); err != nil {
				return fmt.Errorf("encode value in %q: %w", tableName, err)
			}
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("iterate rows from %q: %w", tableName, err)
	}

	appendUint32(buf, rowCount)
	return nil
}

type columnInfo struct {
	name string
	pk   int
}

func inspectTableColumns(ctx context.Context, db *sql.DB, tableName string) (allCols []string, pkCols []string, retErr error) {
	if !isSafeSQLIdentifier(tableName) {
		return nil, nil, fmt.Errorf("unsafe table identifier %q: %w", tableName, ErrVerificationFailed)
	}
	rows, err := db.QueryContext(ctx, `SELECT cid, name, pk FROM pragma_table_info(?) ORDER BY cid ASC;`, tableName)
	if err != nil {
		return nil, nil, fmt.Errorf("inspect pragma_table_info(%q): %w", tableName, err)
	}
	defer func() {
		if closeErr := rows.Close(); closeErr != nil {
			retErr = errors.Join(retErr, fmt.Errorf("close pragma_table_info(%q): %w", tableName, closeErr))
		}
	}()

	var pkList []columnInfo
	for rows.Next() {
		var (
			cid     int
			name    string
			pkOrder int
		)
		if err := rows.Scan(&cid, &name, &pkOrder); err != nil {
			return nil, nil, fmt.Errorf("scan table_info(%q): %w", tableName, err)
		}
		if !isSafeSQLIdentifier(name) {
			return nil, nil, fmt.Errorf("unsafe column identifier %q.%q: %w", tableName, name, ErrVerificationFailed)
		}
		allCols = append(allCols, name)
		if pkOrder > 0 {
			pkList = append(pkList, columnInfo{name: name, pk: pkOrder})
		}
	}
	if err := rows.Err(); err != nil {
		return nil, nil, fmt.Errorf("iterate table_info(%q): %w", tableName, err)
	}

	sort.Slice(pkList, func(i, j int) bool {
		return pkList[i].pk < pkList[j].pk
	})
	pkCols = make([]string, len(pkList))
	for i, pk := range pkList {
		pkCols[i] = pk.name
	}
	return allCols, pkCols, nil
}

func buildOrderedSelectSQL(tableName string, cols, orderCols []string) string {
	var b strings.Builder
	b.WriteString("SELECT ")
	for i, c := range cols {
		if i > 0 {
			b.WriteString(", ")
		}
		b.WriteByte('"')
		b.WriteString(c)
		b.WriteByte('"')
	}
	b.WriteString(" FROM \"")
	b.WriteString(tableName)
	b.WriteString("\" ORDER BY ")
	for i, c := range orderCols {
		if i > 0 {
			b.WriteString(", ")
		}
		b.WriteByte('"')
		b.WriteString(c)
		b.WriteByte('"')
		b.WriteString(" ASC")
	}
	b.WriteByte(';')
	return b.String()
}

func isSafeSQLIdentifier(name string) bool {
	if name == "" {
		return false
	}
	for i := 0; i < len(name); i++ {
		ch := name[i]
		if (ch < 'a' || ch > 'z') && (ch < '0' || ch > '9') && ch != '_' {
			return false
		}
	}
	return true
}

func appendSQLiteValue(buf *bytes.Buffer, v any) error {
	switch val := v.(type) {
	case nil:
		buf.WriteByte('N')
	case int64:
		buf.WriteByte('I')
		var raw [8]byte
		binary.BigEndian.PutUint64(raw[:], uint64(val)) //nolint:gosec // Intentional bitwise serialization of signed 64-bit SQLite integer for canonical digesting.
		buf.Write(raw[:])
	case float64:
		buf.WriteByte('F')
		if val == 0 {
			val = 0
		}
		var raw [8]byte
		binary.BigEndian.PutUint64(raw[:], math.Float64bits(val))
		buf.Write(raw[:])
	case string:
		buf.WriteByte('T')
		appendLenPrefixedString(buf, val)
	case []byte:
		buf.WriteByte('B')
		appendLenPrefixedBytes(buf, val)
	default:
		return fmt.Errorf("unsupported sqlite storage class %T", v)
	}
	return nil
}

func appendUint32(buf *bytes.Buffer, n int) {
	var raw [4]byte
	u := uint32(max(n, 0)) //nolint:gosec // Canonical table counts and field lengths are bounded well below MaxUint32.
	binary.BigEndian.PutUint32(raw[:], u)
	buf.Write(raw[:])
}

func appendLenPrefixedString(buf *bytes.Buffer, s string) {
	appendUint32(buf, len(s))
	buf.WriteString(s)
}

func appendLenPrefixedBytes(buf *bytes.Buffer, b []byte) {
	appendUint32(buf, len(b))
	buf.Write(b)
}
