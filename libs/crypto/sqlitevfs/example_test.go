// SPDX-License-Identifier: BSD-3-Clause

package sqlitevfs_test

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"

	ppcrypto "github.com/ladrost/princesspink/libs/crypto"
	"github.com/ladrost/princesspink/libs/crypto/sqlitevfs"
)

func ExampleRegister() {
	ctx := context.Background()
	dir, err := os.MkdirTemp("", "princesspink-sqlitevfs-example-*")
	if err != nil {
		panic(err)
	}
	defer func() {
		if rmErr := os.RemoveAll(dir); rmErr != nil {
			panic(rmErr)
		}
	}()

	dek, err := ppcrypto.GenerateDEK()
	if err != nil {
		panic(err)
	}

	reg, err := sqlitevfs.Register(dir, dek, sqlitevfs.WithScope("0193a8b2-c4d5-7e6f-8a9b-0c1d2e3f4a5b"))
	if err != nil {
		panic(err)
	}
	defer func() {
		if closeErr := reg.Close(); closeErr != nil {
			panic(closeErr)
		}
	}()

	db, err := reg.OpenDB(ctx, "egg_reserve.sqlite")
	if err != nil {
		panic(err)
	}

	if _, err = db.ExecContext(ctx, "CREATE TABLE meta (k TEXT PRIMARY KEY, v TEXT NOT NULL);"); err != nil {
		panic(err)
	}
	if _, err = db.ExecContext(ctx, "INSERT INTO meta (k, v) VALUES ('genome_note', 'CONFIDENTIAL_SAMPLE');"); err != nil {
		panic(err)
	}

	var value string
	if err = db.QueryRowContext(ctx, "SELECT v FROM meta WHERE k = 'genome_note';").Scan(&value); err != nil {
		panic(err)
	}
	if err = reg.CheckpointAndClose(ctx, db); err != nil {
		panic(err)
	}

	rawOnDisk, err := os.ReadFile(filepath.Join(dir, "egg_reserve.sqlite"))
	if err != nil {
		panic(err)
	}

	fmt.Println(value)
	fmt.Println(bytes.Contains(rawOnDisk, []byte("CONFIDENTIAL_SAMPLE")))
	fmt.Println(bytes.Contains(rawOnDisk, []byte("SQLite format 3")))
	// Output:
	// CONFIDENTIAL_SAMPLE
	// false
	// false
}
