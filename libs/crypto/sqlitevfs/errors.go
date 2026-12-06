// SPDX-License-Identifier: BSD-3-Clause

package sqlitevfs

import "errors"

var (
	// ErrInvalidKey indicates that the supplied 256-bit DEK does not have the
	// required 32-byte length.
	ErrInvalidKey = errors.New("sqlitevfs: invalid encryption key")

	// ErrInvalidPageSize indicates that a configured SQLite page size is not a
	// supported SQLite power of two in [512, 65536].
	ErrInvalidPageSize = errors.New("sqlitevfs: invalid sqlite page size")

	// ErrInvalidReserveBytes indicates that Page 1 of a main database does not
	// reserve at least [ReserveBytes] (28) bytes per page for the AES-256-GCM
	// nonce and authentication tag.
	ErrInvalidReserveBytes = errors.New("sqlitevfs: page 1 reserve_bytes must equal 28")

	// ErrInvalidPath indicates that a database or journal filename is empty,
	// contains NUL bytes, or attempts to escape the confined root directory.
	ErrInvalidPath = errors.New("sqlitevfs: invalid or escaping file path")

	// ErrPageTampered indicates that AES-256-GCM authentication failed for a
	// database page, WAL block, journal block, or file header (wrong key, wrong
	// scope, corrupted bytes, or swapped pages/blocks).
	ErrPageTampered = errors.New("sqlitevfs: encrypted page authentication failed")

	// ErrClosed indicates that an operation was attempted after the VFS
	// [Registration] was closed.
	ErrClosed = errors.New("sqlitevfs: vfs registration is closed")
)
