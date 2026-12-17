// SPDX-License-Identifier: BSD-3-Clause

package repository

import (
	"context"
	"crypto/sha512"
	"encoding/hex"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	sharedcfg "github.com/ladrost/princesspink/libs/config"
	"github.com/ladrost/princesspink/libs/crypto"
	"github.com/ladrost/princesspink/libs/uuid"
)

const testUserAdminHexKEK = "00112233445566778899aabbccddeeff00112233445566778899aabbccddeeff" +
	"ffeeddccbbaa99887766554433221100ffeeddccbbaa99887766554433221100"

type stubRow struct {
	vals []any
	err  error
}

func (r stubRow) Scan(dest ...any) error {
	if r.err != nil {
		return r.err
	}
	return assignRowValues(r.vals, dest)
}

type stubRows struct {
	data    [][]any
	idx     int
	err     error
	closed  bool
	scanErr error
}

func (r *stubRows) Close()                                       { r.closed = true }
func (r *stubRows) Err() error                                   { return r.err }
func (r *stubRows) CommandTag() pgconn.CommandTag                { return pgconn.CommandTag{} }
func (r *stubRows) FieldDescriptions() []pgconn.FieldDescription { return nil }
func (r *stubRows) RawValues() [][]byte                          { return nil }
func (r *stubRows) Conn() *pgx.Conn                              { return nil }
func (r *stubRows) TypeMap() *pgtype.Map                         { return nil }

func (r *stubRows) Values() ([]any, error) {
	if r.idx <= 0 || r.idx > len(r.data) {
		return nil, pgx.ErrNoRows
	}
	return r.data[r.idx-1], nil
}

func (r *stubRows) Next() bool {
	if r.closed || r.idx >= len(r.data) {
		return false
	}
	r.idx++
	return true
}

func (r *stubRows) Scan(dest ...any) error {
	if r.scanErr != nil {
		return r.scanErr
	}
	if r.idx <= 0 || r.idx > len(r.data) {
		return pgx.ErrNoRows
	}
	return assignRowValues(r.data[r.idx-1], dest)
}

func assignRowValues(src, dest []any) error {
	if len(src) != len(dest) {
		return fmt.Errorf("column count mismatch: have %d, want %d", len(src), len(dest))
	}
	for i := range src {
		dv := reflect.ValueOf(dest[i])
		if dv.Kind() != reflect.Pointer || dv.IsNil() {
			return fmt.Errorf("dest[%d] is not a non-nil pointer (%T)", i, dest[i])
		}
		target := dv.Elem()
		val := src[i]
		if val == nil {
			target.Set(reflect.Zero(target.Type()))
			continue
		}
		if ptrTarget := dv.Type().Elem(); ptrTarget.Kind() == reflect.Pointer {
			if reflect.ValueOf(val).Kind() != reflect.Pointer {
				elem := reflect.New(ptrTarget.Elem())
				sv := reflect.ValueOf(val)
				if sv.Type().AssignableTo(ptrTarget.Elem()) {
					elem.Elem().Set(sv)
				} else if sv.Type().ConvertibleTo(ptrTarget.Elem()) {
					elem.Elem().Set(sv.Convert(ptrTarget.Elem()))
				} else {
					return fmt.Errorf("cannot box %T into %s at column %d", val, ptrTarget, i)
				}
				target.Set(elem)
				continue
			}
		}
		sv := reflect.ValueOf(val)
		if sv.Type().AssignableTo(target.Type()) {
			target.Set(sv)
			continue
		}
		if sv.Type().ConvertibleTo(target.Type()) {
			target.Set(sv.Convert(target.Type()))
			continue
		}
		return fmt.Errorf("cannot assign %T to %s at column %d", val, target.Type(), i)
	}
	return nil
}

type sqlRule struct {
	contains []string
	row      []any
	rows     [][]any
	tag      pgconn.CommandTag
	err      error
	fn       func(sql string, args []any) ([]any, [][]any, pgconn.CommandTag, error)
}

type scriptedDB struct {
	mu          sync.Mutex
	rules       []sqlRule
	beginErr    error
	commitErr   error
	rollbackErr error
	fallbackTag pgconn.CommandTag
}

func newScriptedDB(rules ...sqlRule) *scriptedDB {
	return &scriptedDB{
		rules:       rules,
		fallbackTag: pgconn.NewCommandTag("OK 1"),
	}
}

func (db *scriptedDB) matchLocked(sql string, args []any) (*sqlRule, []any, [][]any, pgconn.CommandTag, error) {
	for i := range db.rules {
		r := &db.rules[i]
		matched := true
		for _, sub := range r.contains {
			if !strings.Contains(sql, sub) {
				matched = false
				break
			}
		}
		if !matched {
			continue
		}
		if r.fn != nil {
			row, rows, tag, err := r.fn(sql, args)
			return r, row, rows, tag, err
		}
		return r, r.row, r.rows, r.tag, r.err
	}
	return nil, nil, nil, db.fallbackTag, nil
}

func (db *scriptedDB) BeginTx(_ context.Context, _ pgx.TxOptions) (pgx.Tx, error) {
	db.mu.Lock()
	defer db.mu.Unlock()
	if db.beginErr != nil {
		return nil, db.beginErr
	}
	return &scriptedTx{db: db}, nil
}

func (db *scriptedDB) Exec(_ context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	db.mu.Lock()
	defer db.mu.Unlock()
	rule, _, _, tag, err := db.matchLocked(sql, args)
	if err != nil {
		return pgconn.CommandTag{}, err
	}
	if rule == nil {
		return db.fallbackTag, nil
	}
	return tag, nil
}

func (db *scriptedDB) Query(_ context.Context, sql string, args ...any) (pgx.Rows, error) {
	db.mu.Lock()
	defer db.mu.Unlock()
	return db.buildRowsLocked(sql, args)
}

func (db *scriptedDB) buildRowsLocked(sql string, args []any) (*stubRows, error) {
	_, _, rows, _, err := db.matchLocked(sql, args)
	if err != nil {
		return nil, err
	}
	cloned := make([][]any, len(rows))
	for i := range rows {
		cloned[i] = slices.Clone(rows[i])
	}
	return &stubRows{data: cloned}, nil
}

func (db *scriptedDB) QueryRow(_ context.Context, sql string, args ...any) pgx.Row {
	db.mu.Lock()
	defer db.mu.Unlock()
	rule, row, _, _, err := db.matchLocked(sql, args)
	if err != nil {
		return stubRow{err: err}
	}
	if rule == nil || row == nil {
		return stubRow{err: pgx.ErrNoRows}
	}
	return stubRow{vals: slices.Clone(row)}
}

type scriptedTx struct {
	db         *scriptedDB
	committed  bool
	rolledBack bool
}

func (t *scriptedTx) Begin(ctx context.Context) (pgx.Tx, error) {
	return t.db.BeginTx(ctx, pgx.TxOptions{})
}
func (t *scriptedTx) Commit(_ context.Context) error {
	if t.db.commitErr != nil {
		return t.db.commitErr
	}
	t.committed = true
	return nil
}
func (t *scriptedTx) Rollback(_ context.Context) error {
	if t.committed || t.rolledBack {
		return pgx.ErrTxClosed
	}
	if t.db.rollbackErr != nil {
		return t.db.rollbackErr
	}
	t.rolledBack = true
	return nil
}
func (t *scriptedTx) CopyFrom(_ context.Context, _ pgx.Identifier, _ []string, _ pgx.CopyFromSource) (int64, error) {
	return 0, nil
}
func (t *scriptedTx) SendBatch(_ context.Context, _ *pgx.Batch) pgx.BatchResults { return nil }
func (t *scriptedTx) LargeObjects() pgx.LargeObjects                             { return pgx.LargeObjects{} }
func (t *scriptedTx) Prepare(_ context.Context, _, _ string) (*pgconn.StatementDescription, error) {
	return nil, nil
}
func (t *scriptedTx) Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	return t.db.Exec(ctx, sql, args...)
}
func (t *scriptedTx) Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
	return t.db.Query(ctx, sql, args...)
}
func (t *scriptedTx) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	return t.db.QueryRow(ctx, sql, args...)
}
func (t *scriptedTx) Conn() *pgx.Conn { return nil }

type stubSweepConn struct {
	db       *scriptedDB
	released bool
}

func (c *stubSweepConn) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	return c.db.QueryRow(ctx, sql, args...)
}

func (c *stubSweepConn) Release() {
	c.released = true
}

func mustArg[T any](args []any, i int) T {
	v, ok := args[i].(T)
	if !ok {
		var zero T
		panic(fmt.Sprintf("arg[%d]: got %T, want %T", i, args[i], zero))
	}
	return v
}

func newTestSchemaRingAndKEK(t *testing.T) (*crypto.KeyRing, *crypto.KEKPrivateKey, sharedcfg.EncryptionConfig) {
	t.Helper()

	encCfg := sharedcfg.EncryptionConfig{
		KEK:           sharedcfg.NewSecret(testUserAdminHexKEK),
		AEADAlgorithm: sharedcfg.AEADAlgorithmAES256GCM,
		TLSRequirePQ:  true,
	}
	kek, err := DeriveKEK(encCfg)
	if err != nil {
		t.Fatalf("DeriveKEK: %v", err)
	}
	dek, err := crypto.GenerateDEK()
	if err != nil {
		t.Fatalf("GenerateDEK: %v", err)
	}
	defer crypto.ZeroBytes(dek)

	ring, err := crypto.NewKeyRing(crypto.KeyEntry{
		Version:   1,
		Algorithm: crypto.AlgAES256GCM,
		Status:    crypto.KeyStatusActive,
		DEK:       dek,
	})
	if err != nil {
		t.Fatalf("NewKeyRing: %v", err)
	}
	t.Cleanup(ring.Zeroize)
	return ring, kek, encCfg
}

func testSHA384Digest(label string) []byte {
	sum := sha512.Sum384([]byte(label))
	return sum[:]
}

func testSHA384Hex(label string) string {
	return hex.EncodeToString(testSHA384Digest(label))
}

var fixedTestNow = time.Date(2026, 12, 17, 13, 0, 0, 0, time.UTC)

func mustTestUUID(t *testing.T) uuid.UUID {
	t.Helper()
	id, err := uuid.NewV7()
	if err != nil {
		t.Fatalf("NewV7: %v", err)
	}
	return id
}

func mustTestUserID(t *testing.T) uuid.UserID {
	t.Helper()
	id, err := uuid.NewUserID()
	if err != nil {
		t.Fatalf("NewUserID: %v", err)
	}
	return id
}

func mustTestGroupID(t *testing.T) uuid.GroupID {
	t.Helper()
	id, err := uuid.NewGroupID()
	if err != nil {
		t.Fatalf("NewGroupID: %v", err)
	}
	return id
}

func mustTestCorrID(t *testing.T) uuid.CorrelationID {
	t.Helper()
	id, err := uuid.NewCorrelationID()
	if err != nil {
		t.Fatalf("NewCorrelationID: %v", err)
	}
	return id
}
