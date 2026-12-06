// SPDX-License-Identifier: BSD-3-Clause

// Package sqlitevfs provides PrincessPink's pure-Go encrypting SQLite Virtual
// File System (VFS) adapter on top of modernc.org/sqlite/vfs (ADR-0024 §5.2,
// ADR-0011, ADR-0023).
//
// Registering an encrypted VFS through [Register] keeps 100% of PrincessPink's
// SQLite persistence CGO_ENABLED=0 for static Linux distroless/static builds
// while guaranteeing that zero plaintext SQLite database pages, WAL frames, or
// rollback journal bytes ever touch local disk or PVCs:
//
//   - Main database files store every page (default 4 KiB) encrypted in place
//     using AES-256-GCM with per-page HKDF-SHA-384 subkeys, page-index AAD, and
//     fresh 12-byte CSPRNG nonces plus 16-byte authentication tags stored in
//     SQLite's native 28-byte reserved page trailer ([ReserveBytes] = 28).
//     Newly created databases are initialized directly with an encrypted Page 1
//     carrying header byte 20 = 28 so SQLite reserves the 28-byte trailer on
//     every page automatically without ever overwriting B-tree payloads.
//   - Write-ahead log (-wal), rollback journal (-journal), and super-journal
//     (-mj*) files are encrypted with 4 KiB AES-256-GCM authenticated blocks
//     and an encrypted 64-byte header whose per-file salt rotates on
//     Truncate(0), preventing plaintext leakage and post-checkpoint replay.
//   - All file access is confined strictly inside the caller's root directory
//     using Go's [os.Root] so untrusted paths or journal references can never
//     escape the database directory.
//
// # WAL Mode and Eco Modus Drains
//
// Because modernc.org/sqlite/vfs does not expose shared memory, SQLite WAL mode
// operates under exclusive locking (PRAGMA locking_mode=EXCLUSIVE; PRAGMA
// journal_mode=WAL) with a single-connection pool. [Registration.OpenDB]
// configures these pragmas automatically (configurable via [WithWALMode] and
// [WithBusyTimeout]), and [Registration.CheckpointAndClose] executes
// PRAGMA wal_checkpoint(TRUNCATE) before closing handles for Eco Modus SIGTERM
// drains and ppenc-stream1 Azure Blob uploads (ADR-0018, ADR-0024).
//
// See [ADR-0024] and [ADR-0014] for full architecture and documentation
// standards.
//
// [ADR-0014]: https://github.com/ladrost/princesspink/blob/main/docs/architecture/ADR-0014-compulsory-go-and-open-source-source-code-documentation.md
// [ADR-0024]: https://github.com/ladrost/princesspink/blob/main/docs/architecture/ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md
package sqlitevfs
