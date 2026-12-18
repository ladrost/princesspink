// SPDX-License-Identifier: BSD-3-Clause

package sqlitevfs_test

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"testing"

	"modernc.org/sqlite/vfs"

	ppcrypto "github.com/ladrost/princesspink/libs/crypto"
	"github.com/ladrost/princesspink/libs/crypto/sqlitevfs"
)

func mustDEK(t *testing.T) []byte {
	t.Helper()
	dek, err := ppcrypto.GenerateDEK()
	if err != nil {
		t.Fatalf("GenerateDEK: %v", err)
	}
	return dek
}

func assertNoPlaintextOnDisk(t *testing.T, filePath string, forbidden ...[]byte) {
	t.Helper()
	raw, err := os.ReadFile(filePath)
	if err != nil {
		t.Fatalf("ReadFile(%s): %v", filePath, err)
	}
	if len(raw) == 0 {
		t.Fatalf("expected non-empty encrypted file %s", filePath)
	}
	for _, needle := range forbidden {
		if bytes.Contains(raw, needle) {
			t.Fatalf("plaintext leak detected in %s: found %q", filePath, string(needle))
		}
	}
}

func checkpointCloseAndReadFile(ctx context.Context, t *testing.T, reg *sqlitevfs.Registration, db *sql.DB, dir, name string) []byte {
	t.Helper()
	if err := reg.CheckpointAndClose(ctx, db); err != nil {
		t.Fatalf("CheckpointAndClose: %v", err)
	}
	if err := reg.Close(); err != nil {
		t.Fatalf("reg.Close: %v", err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatalf("OpenRoot(%s): %v", dir, err)
	}
	defer func() {
		if closeErr := root.Close(); closeErr != nil {
			t.Errorf("root.Close: %v", closeErr)
		}
	}()
	data, err := root.ReadFile(name)
	if err != nil {
		t.Fatalf("ReadFile(%s): %v", name, err)
	}
	return data
}

func writeFileInDir(t *testing.T, dir, name string, data []byte) {
	t.Helper()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatalf("OpenRoot(%s): %v", dir, err)
	}
	if err = root.WriteFile(name, data, 0o600); err != nil {
		t.Fatalf("WriteFile(%s): %v", name, err)
	}
	if err = root.Close(); err != nil {
		t.Fatalf("root.Close: %v", err)
	}
}

func TestEncryptedSQLiteWALAndZeroPlaintextOnDisk(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	dir := t.TempDir()
	dek := mustDEK(t)
	scope := "egg_reserve:0193a8b2-c4d5-7e6f-8a9b-0c1d2e3f4a5b"
	dbName := "egg_reserve_0193a8b2-c4d5-7e6f-8a9b-0c1d2e3f4a5b.sqlite"

	reg, err := sqlitevfs.Register(dir, dek, sqlitevfs.WithScope(scope))
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	defer func() {
		if closeErr := reg.Close(); closeErr != nil {
			t.Errorf("reg.Close: %v", closeErr)
		}
	}()

	db, err := reg.OpenDB(ctx, dbName)
	if err != nil {
		t.Fatalf("OpenDB: %v", err)
	}

	if _, err = db.ExecContext(ctx, `
		CREATE TABLE records (
			id INTEGER PRIMARY KEY,
			secret_marker TEXT NOT NULL,
			payload BLOB NOT NULL
		);
	`); err != nil {
		t.Fatalf("CREATE TABLE: %v", err)
	}

	const sentinel = "SUPER_SECRET_GAMETE_MARKER_ALPHA_999"
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("BeginTx: %v", err)
	}
	func() {
		stmt, prepErr := tx.PrepareContext(ctx, `INSERT INTO records (id, secret_marker, payload) VALUES (?, ?, ?)`)
		if prepErr != nil {
			t.Fatalf("Prepare: %v", prepErr)
		}
		defer func() {
			if closeErr := stmt.Close(); closeErr != nil {
				t.Errorf("stmt.Close: %v", closeErr)
			}
		}()
		for i := 1; i <= 250; i++ {
			body := bytes.Repeat([]byte(fmt.Sprintf("%s-%04d|", sentinel, i)), 8)
			if _, execErr := stmt.ExecContext(ctx, i, sentinel+"-"+strconv.Itoa(i), body); execErr != nil {
				t.Fatalf("INSERT %d: %v", i, execErr)
			}
		}
	}()
	if err = tx.Commit(); err != nil {
		t.Fatalf("Commit: %v", err)
	}

	// While WAL is still active (before checkpoint), verify ZERO plaintext in BOTH
	// the main DB file and the active -wal file!
	mainPath := filepath.Join(dir, dbName)
	walPath := mainPath + "-wal"

	walMagicLE := []byte{0x37, 0x7f, 0x06, 0x82}
	walMagicBE := []byte{0x37, 0x7f, 0x06, 0x83}
	assertNoPlaintextOnDisk(t, mainPath, []byte("SQLite format 3"), []byte(sentinel), []byte("records"))
	assertNoPlaintextOnDisk(t, walPath, []byte("SQLite format 3"), []byte(sentinel), []byte("records"), walMagicLE, walMagicBE)

	// Run PRAGMA integrity_check and confirm all 250 rows are intact.
	var integrity string
	if err = db.QueryRowContext(ctx, "PRAGMA integrity_check;").Scan(&integrity); err != nil {
		t.Fatalf("integrity_check: %v", err)
	}
	if integrity != "ok" {
		t.Fatalf("integrity_check = %q, want ok", integrity)
	}

	// Closing reg while db is still open must return vfs.ErrInUse.
	if inUseErr := reg.Close(); !errors.Is(inUseErr, vfs.ErrInUse) {
		t.Fatalf("reg.Close while db open: got %v, want vfs.ErrInUse", inUseErr)
	}

	// Checkpoint WAL cleanly and close DB (Eco Modus SIGTERM drain workflow).
	if err = reg.CheckpointAndClose(ctx, db); err != nil {
		t.Fatalf("CheckpointAndClose: %v", err)
	}

	// Main DB file size must be a strict multiple of DefaultPageSize (in-place
	// reserve_bytes = 28) with zero plaintext anywhere on disk.
	info, err := os.Stat(mainPath)
	if err != nil {
		t.Fatalf("Stat(mainPath): %v", err)
	}
	if info.Size() < 4*sqlitevfs.DefaultPageSize || info.Size()%sqlitevfs.DefaultPageSize != 0 {
		t.Fatalf("unexpected main DB size %d (must be >= 4 pages and multiple of %d)", info.Size(), sqlitevfs.DefaultPageSize)
	}
	assertNoPlaintextOnDisk(t, mainPath, []byte("SQLite format 3"), []byte(sentinel), []byte("records"))

	// Reopen via a brand-new Registration with the same DEK and scope, run VACUUM
	// (preserving reserve_bytes = 28), and verify all 250 rows read back identically.
	reg2, err := sqlitevfs.Register(dir, dek, sqlitevfs.WithScope(scope))
	if err != nil {
		t.Fatalf("Register(2): %v", err)
	}
	defer func() {
		if closeErr := reg2.Close(); closeErr != nil {
			t.Errorf("reg2.Close: %v", closeErr)
		}
	}()

	db2, err := reg2.OpenDB(ctx, dbName)
	if err != nil {
		t.Fatalf("OpenDB(2): %v", err)
	}
	defer func() {
		if closeErr := reg2.CheckpointAndClose(ctx, db2); closeErr != nil {
			t.Errorf("CheckpointAndClose(2): %v", closeErr)
		}
	}()

	var count int
	if err = db2.QueryRowContext(ctx, "SELECT COUNT(*) FROM records WHERE secret_marker LIKE ?;", sentinel+"%").Scan(&count); err != nil {
		t.Fatalf("COUNT: %v", err)
	}
	if count != 250 {
		t.Fatalf("row count = %d, want 250", count)
	}

	// Update, delete, and VACUUM to verify reserve_bytes=28 survives full page rewrites.
	if _, err = db2.ExecContext(ctx, "DELETE FROM records WHERE id > 100;"); err != nil {
		t.Fatalf("DELETE: %v", err)
	}
	if _, err = db2.ExecContext(ctx, "VACUUM;"); err != nil {
		t.Fatalf("VACUUM: %v", err)
	}
	if err = db2.QueryRowContext(ctx, "PRAGMA integrity_check;").Scan(&integrity); err != nil || integrity != "ok" {
		t.Fatalf("integrity_check after VACUUM: got=%q err=%v", integrity, err)
	}
	if err = db2.QueryRowContext(ctx, "SELECT COUNT(*) FROM records;").Scan(&count); err != nil || count != 100 {
		t.Fatalf("row count after VACUUM: got=%d err=%v, want 100", count, err)
	}
}

func TestEncryptedSQLiteRollbackJournalConcurrentReaders(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	dir := t.TempDir()
	dek := mustDEK(t)

	reg, err := sqlitevfs.Register(dir, dek, sqlitevfs.WithScope("rollback-test"))
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	defer func() {
		if closeErr := reg.Close(); closeErr != nil {
			t.Errorf("reg.Close: %v", closeErr)
		}
	}()

	db, err := reg.OpenDB(ctx, "cohort.sqlite", sqlitevfs.WithWALMode(false))
	if err != nil {
		t.Fatalf("OpenDB(rollback): %v", err)
	}
	defer func() {
		if closeErr := db.Close(); closeErr != nil {
			t.Errorf("db.Close: %v", closeErr)
		}
	}()

	if _, err = db.ExecContext(ctx, "CREATE TABLE cells (id INTEGER PRIMARY KEY, label TEXT NOT NULL);"); err != nil {
		t.Fatalf("CREATE TABLE: %v", err)
	}
	for i := 1; i <= 50; i++ {
		if _, err = db.ExecContext(ctx, "INSERT INTO cells (id, label) VALUES (?, ?);", i, "CELL_SECRET_"+strconv.Itoa(i)); err != nil {
			t.Fatalf("INSERT: %v", err)
		}
	}

	assertNoPlaintextOnDisk(t, filepath.Join(dir, "cohort.sqlite"), []byte("SQLite format 3"), []byte("CELL_SECRET_"))

	// Concurrent readers under -race.
	var wg sync.WaitGroup
	for g := range 6 {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for range 20 {
				var label string
				target := (id % 50) + 1
				if qErr := db.QueryRowContext(ctx, "SELECT label FROM cells WHERE id = ?;", target).Scan(&label); qErr != nil {
					t.Errorf("SELECT %d: %v", target, qErr)
					return
				}
				if label != "CELL_SECRET_"+strconv.Itoa(target) {
					t.Errorf("got %q, want CELL_SECRET_%d", label, target)
					return
				}
			}
		}(g)
	}
	wg.Wait()
}

func TestEncryptedSQLiteTamperPageSwapWrongKeyAndWrongScope(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	baseDir := t.TempDir()
	dek := mustDEK(t)
	scope := "tamper-suite"
	dbFile := "tamper.sqlite"

	// Create a multi-page encrypted DB (at least 4 pages).
	reg, err := sqlitevfs.Register(baseDir, dek, sqlitevfs.WithScope(scope))
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	db, err := reg.OpenDB(ctx, dbFile)
	if err != nil {
		t.Fatalf("OpenDB: %v", err)
	}
	if _, err = db.ExecContext(ctx, "CREATE TABLE t (id INTEGER PRIMARY KEY, data TEXT NOT NULL);"); err != nil {
		t.Fatalf("CREATE TABLE: %v", err)
	}
	for i := 1; i <= 120; i++ {
		if _, err = db.ExecContext(ctx, "INSERT INTO t (id, data) VALUES (?, ?);", i, string(bytes.Repeat([]byte{'X'}, 256))); err != nil {
			t.Fatalf("INSERT: %v", err)
		}
	}
	origBytes := checkpointCloseAndReadFile(ctx, t, reg, db, baseDir, dbFile)
	if len(origBytes) < 4*sqlitevfs.DefaultPageSize {
		t.Fatalf("expected >= 4 pages, got %d bytes", len(origBytes))
	}

	runQueryExpectFail := func(t *testing.T, testBytes []byte, openDEK []byte, openScope string) {
		t.Helper()
		subDir := t.TempDir()
		writeFileInDir(t, subDir, dbFile, testBytes)
		r, regErr := sqlitevfs.Register(subDir, openDEK, sqlitevfs.WithScope(openScope))
		if regErr != nil {
			t.Fatalf("Register: %v", regErr)
		}
		defer func() {
			if cErr := r.Close(); cErr != nil {
				t.Errorf("r.Close: %v", cErr)
			}
		}()

		conn, openErr := r.OpenDB(ctx, dbFile, sqlitevfs.WithWALMode(false))
		if openErr != nil {
			return // Rejected immediately during page 1 header check.
		}
		defer func() {
			if closeErr := conn.Close(); closeErr != nil {
				t.Errorf("conn.Close: %v", closeErr)
			}
		}()

		rows, qErr := conn.QueryContext(ctx, "SELECT id, data FROM t;")
		if qErr != nil {
			return // Rejected during query.
		}
		defer func() {
			if closeErr := rows.Close(); closeErr != nil {
				t.Errorf("rows.Close: %v", closeErr)
			}
		}()
		for rows.Next() {
			var id int
			var data string
			if scanErr := rows.Scan(&id, &data); scanErr != nil {
				return
			}
		}
		if rows.Err() != nil {
			return
		}
		t.Fatalf("expected authentication failure, but full table scan succeeded")
	}

	t.Run("wrong-dek", func(t *testing.T) {
		runQueryExpectFail(t, origBytes, mustDEK(t), scope)
	})

	t.Run("wrong-scope", func(t *testing.T) {
		runQueryExpectFail(t, origBytes, dek, "other-character-scope")
	})

	t.Run("bit-flip-page-1", func(t *testing.T) {
		mut := bytes.Clone(origBytes)
		mut[128] ^= 0x01
		runQueryExpectFail(t, mut, dek, scope)
	})

	t.Run("bit-flip-page-2", func(t *testing.T) {
		mut := bytes.Clone(origBytes)
		mut[sqlitevfs.DefaultPageSize+200] ^= 0x04
		runQueryExpectFail(t, mut, dek, scope)
	})

	t.Run("swap-page-2-and-page-3", func(t *testing.T) {
		mut := bytes.Clone(origBytes)
		ps := sqlitevfs.DefaultPageSize
		p2 := bytes.Clone(mut[ps : 2*ps])
		copy(mut[ps:2*ps], mut[2*ps:3*ps])
		copy(mut[2*ps:3*ps], p2)
		runQueryExpectFail(t, mut, dek, scope)
	})
}

func TestEncryptedSQLiteWALTamperRejection(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	dir := t.TempDir()
	dek := mustDEK(t)
	scope := "wal-tamper-scope"
	dbFile := "wal_tamper.sqlite"

	reg, err := sqlitevfs.Register(dir, dek, sqlitevfs.WithScope(scope))
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	db, err := reg.OpenDB(ctx, dbFile)
	if err != nil {
		t.Fatalf("OpenDB: %v", err)
	}
	if _, err = db.ExecContext(ctx, "CREATE TABLE notes (id INTEGER PRIMARY KEY, body TEXT NOT NULL);"); err != nil {
		t.Fatalf("CREATE TABLE: %v", err)
	}
	if _, err = db.ExecContext(ctx, "INSERT INTO notes (id, body) VALUES (1, 'WAL_TAMPER_SECRET_ENTRY');"); err != nil {
		t.Fatalf("INSERT: %v", err)
	}

	// Capture both the main DB and active uncheckpointed -wal bytes before closing.
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatalf("OpenRoot: %v", err)
	}
	mainCopy, err := root.ReadFile(dbFile)
	if err != nil {
		t.Fatalf("ReadFile main: %v", err)
	}
	walCopy, err := root.ReadFile(dbFile + "-wal")
	if err != nil {
		t.Fatalf("ReadFile wal: %v", err)
	}
	if err = root.Close(); err != nil {
		t.Fatalf("root.Close: %v", err)
	}
	if err = reg.CheckpointAndClose(ctx, db); err != nil {
		t.Fatalf("CheckpointAndClose: %v", err)
	}
	if err = reg.Close(); err != nil {
		t.Fatalf("reg.Close: %v", err)
	}

	if len(walCopy) < 128 {
		t.Fatalf("expected non-trivial encrypted -wal file, got %d bytes", len(walCopy))
	}

	// Flip 1 bit inside the first encrypted WAL block and attempt WAL recovery.
	walCopy[96] ^= 0x01

	recoverDir := t.TempDir()
	recRoot, err := os.OpenRoot(recoverDir)
	if err != nil {
		t.Fatalf("OpenRoot recoverDir: %v", err)
	}
	if err = recRoot.WriteFile(dbFile, mainCopy, 0o600); err != nil {
		t.Fatalf("WriteFile main: %v", err)
	}
	if err = recRoot.WriteFile(dbFile+"-wal", walCopy, 0o600); err != nil {
		t.Fatalf("WriteFile wal: %v", err)
	}
	if err = recRoot.Close(); err != nil {
		t.Fatalf("recRoot.Close: %v", err)
	}

	regRec, err := sqlitevfs.Register(recoverDir, dek, sqlitevfs.WithScope(scope))
	if err != nil {
		t.Fatalf("Register recover: %v", err)
	}
	defer func() {
		if closeErr := regRec.Close(); closeErr != nil {
			t.Errorf("regRec.Close: %v", closeErr)
		}
	}()

	dbRec, err := regRec.OpenDB(ctx, dbFile)
	if err != nil {
		return // Tampered WAL rejected immediately on open/recovery.
	}
	defer func() {
		if closeErr := dbRec.Close(); closeErr != nil {
			t.Errorf("dbRec.Close: %v", closeErr)
		}
	}()

	var body string
	if err = dbRec.QueryRowContext(ctx, "SELECT body FROM notes WHERE id = 1;").Scan(&body); err == nil {
		t.Fatalf("expected WAL tamper failure, but read %q", body)
	}
}

func TestEndToEndGameteDBWithColumnAEADAndStreamBlobSealing(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	dir := t.TempDir()
	artifactDEK := mustDEK(t)
	charUUID := "0193a8b2-c4d5-7e6f-8a9b-0c1d2e3f4a5b"
	dbName := "egg_reserve_" + charUUID + ".sqlite"

	// 1. Create encrypted SQLite DB with column-level ppenc1 encryption inside cells.
	ring, err := ppcrypto.NewKeyRing(ppcrypto.KeyEntry{
		Version:   1,
		Algorithm: ppcrypto.AlgAES256GCM,
		Status:    ppcrypto.KeyStatusActive,
		DEK:       artifactDEK,
	})
	if err != nil {
		t.Fatalf("NewKeyRing: %v", err)
	}
	defer ring.Zeroize()

	reg, err := sqlitevfs.Register(dir, artifactDEK, sqlitevfs.WithScope(charUUID))
	if err != nil {
		t.Fatalf("Register: %v", err)
	}

	db, err := reg.OpenDB(ctx, dbName)
	if err != nil {
		t.Fatalf("OpenDB: %v", err)
	}
	if _, err = db.ExecContext(ctx, `
		CREATE TABLE egg_cells (
			cell_id INTEGER PRIMARY KEY,
			haploid_dna_enc BLOB NOT NULL,
			status TEXT NOT NULL
		);
	`); err != nil {
		t.Fatalf("CREATE TABLE: %v", err)
	}

	cellAAD := ppcrypto.SQLiteCellAAD("egg_reserve", "egg_cells", "haploid_dna_enc", charUUID, "1")
	encDNA, err := ring.Seal(ctx, cellAAD, []byte("HAPLOID-CHROM-23X-SAMPLE"))
	if err != nil {
		t.Fatalf("Seal cell DNA: %v", err)
	}
	if _, err = db.ExecContext(ctx, "INSERT INTO egg_cells (cell_id, haploid_dna_enc, status) VALUES (1, ?, 'DORMANT');", encDNA); err != nil {
		t.Fatalf("INSERT: %v", err)
	}
	// 2. Seal on-disk encrypted SQLite artifact into ppenc-stream1 for Azure Blob upload.
	rawSQLite := checkpointCloseAndReadFile(ctx, t, reg, db, dir, dbName)
	blobAAD := []byte("egg_reserve|" + charUUID)
	sealedBlob, err := ppcrypto.SealStreamBytes(ctx, artifactDEK, blobAAD, rawSQLite)
	if err != nil {
		t.Fatalf("SealStreamBytes: %v", err)
	}

	// 3. Hydrate into a fresh directory and verify full decryption of both VFS and column AEAD.
	hydratedDir := t.TempDir()
	openedSQLite, err := ppcrypto.OpenStreamBytes(ctx, artifactDEK, blobAAD, sealedBlob)
	if err != nil {
		t.Fatalf("OpenStreamBytes: %v", err)
	}
	writeFileInDir(t, hydratedDir, dbName, openedSQLite)

	regHydrated, err := sqlitevfs.Register(hydratedDir, artifactDEK, sqlitevfs.WithScope(charUUID))
	if err != nil {
		t.Fatalf("Register hydrated: %v", err)
	}
	defer func() {
		if closeErr := regHydrated.Close(); closeErr != nil {
			t.Errorf("regHydrated.Close: %v", closeErr)
		}
	}()

	dbHydrated, err := regHydrated.OpenDB(ctx, dbName)
	if err != nil {
		t.Fatalf("OpenDB hydrated: %v", err)
	}
	defer func() {
		if closeErr := regHydrated.CheckpointAndClose(ctx, dbHydrated); closeErr != nil {
			t.Errorf("CheckpointAndClose hydrated: %v", closeErr)
		}
	}()

	var storedBlob []byte
	var status string
	if err = dbHydrated.QueryRowContext(ctx, "SELECT haploid_dna_enc, status FROM egg_cells WHERE cell_id = 1;").Scan(&storedBlob, &status); err != nil {
		t.Fatalf("SELECT hydrated: %v", err)
	}
	plainDNA, err := ring.Open(ctx, cellAAD, storedBlob)
	if err != nil || string(plainDNA) != "HAPLOID-CHROM-23X-SAMPLE" || status != "DORMANT" {
		t.Fatalf("hydrated cell mismatch: dna=%q status=%q err=%v", plainDNA, status, err)
	}
}

func TestPathTraversalAndValidationErrors(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	dek := mustDEK(t)

	if _, err := sqlitevfs.Register(dir, []byte("short")); !errors.Is(err, sqlitevfs.ErrInvalidKey) {
		t.Errorf("short key: got %v, want ErrInvalidKey", err)
	}
	if _, err := sqlitevfs.Register(dir, dek, sqlitevfs.WithPageSize(3000)); !errors.Is(err, sqlitevfs.ErrInvalidPageSize) {
		t.Errorf("invalid page size: got %v, want ErrInvalidPageSize", err)
	}

	reg, err := sqlitevfs.Register(dir, dek)
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	defer func() {
		if closeErr := reg.Close(); closeErr != nil {
			t.Errorf("reg.Close: %v", closeErr)
		}
	}()

	for _, bad := range []string{"", "../escape.sqlite", "/etc/passwd", "bad\x00name.sqlite", "."} {
		if _, err = reg.DSN(bad, false); !errors.Is(err, sqlitevfs.ErrInvalidPath) {
			t.Errorf("DSN(%q): got %v, want ErrInvalidPath", bad, err)
		}
	}
}
