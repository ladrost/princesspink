// SPDX-License-Identifier: BSD-3-Clause

package sqlitevfs

import (
	"context"
	"crypto/hkdf"
	"crypto/sha512"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	ppcrypto "github.com/ladrost/princesspink/libs/crypto"
	// Register the pure-Go modernc.org/sqlite database/sql driver ("sqlite").
	_ "modernc.org/sqlite"
	"modernc.org/sqlite/vfs"
)

const (
	defaultScope       = "default"
	defaultBusyTimeout = 5 * time.Second
	sqliteFileMode     = 0o600
)

type vfsConfig struct {
	scope    string
	pageSize int
}

// Option configures an encrypted SQLite VFS created via [Register].
type Option func(*vfsConfig) error

// WithScope binds an explicit artifact scope (for example a validated
// character_uuid or ejaculation_id) into HKDF-SHA-384 subkey derivation and
// page/block AAD so encrypted files cannot be transplanted across artifacts.
func WithScope(scope string) Option {
	return func(cfg *vfsConfig) error {
		trimmed := strings.TrimSpace(scope)
		if trimmed == "" {
			return fmt.Errorf("scope must not be empty: %w", ErrInvalidPath)
		}
		for i := 0; i < len(trimmed); i++ {
			c := trimmed[i]
			if c == '|' || c < 0x20 || c == 0x7f {
				return fmt.Errorf("scope contains forbidden character %q: %w", c, ErrInvalidPath)
			}
		}
		cfg.scope = trimmed
		return nil
	}
}

// WithPageSize configures the SQLite database page size in bytes (power of two
// in [512, 65536]; default [DefaultPageSize] = 4096).
func WithPageSize(pageSize int) Option {
	return func(cfg *vfsConfig) error {
		if !isValidPageSize(pageSize) {
			return fmt.Errorf("page size %d must be a power of two in [%d,%d]: %w", pageSize, sqliteMinPageSize, sqliteMaxPageSize, ErrInvalidPageSize)
		}
		cfg.pageSize = pageSize
		return nil
	}
}

type openConfig struct {
	walMode     bool
	busyTimeout time.Duration
	readOnly    bool
}

// OpenOption configures [Registration.OpenDB].
type OpenOption func(*openConfig)

// WithWALMode enables or disables SQLite WAL mode (with mandatory
// PRAGMA locking_mode=EXCLUSIVE and a single-connection pool per
// modernc.org/sqlite/vfs requirements). Enabled by default.
func WithWALMode(enabled bool) OpenOption {
	return func(cfg *openConfig) {
		cfg.walMode = enabled
	}
}

// WithBusyTimeout sets the SQLite busy_timeout duration applied by
// [Registration.OpenDB] (default 5s).
func WithBusyTimeout(d time.Duration) OpenOption {
	return func(cfg *openConfig) {
		if d >= 0 {
			cfg.busyTimeout = d
		}
	}
}

// WithReadOnly opens the encrypted SQLite database in read-only mode
// (mode=ro).
func WithReadOnly(readOnly bool) OpenOption {
	return func(cfg *openConfig) {
		cfg.readOnly = readOnly
	}
}

// encryptedVFS implements [vfs.VFS] confining all file operations to an
// [os.Root] and encrypting main DB pages and auxiliary WAL/journal files.
type encryptedVFS struct {
	root     *os.Root
	rootAbs  string
	prk      []byte
	scope    string
	pageSize int

	closed atomic.Bool

	locksMu   sync.Mutex
	pathLocks map[string]*sync.RWMutex
}

func (v *encryptedVFS) lockFor(relPath string) *sync.RWMutex {
	v.locksMu.Lock()
	defer v.locksMu.Unlock()
	mu, ok := v.pathLocks[relPath]
	if !ok {
		mu = &sync.RWMutex{}
		v.pathLocks[relPath] = mu
	}
	return mu
}

// sanitizeRelPath confines an incoming SQLite filename strictly within v.root.
func (v *encryptedVFS) sanitizeRelPath(name string) (string, error) {
	if name == "" {
		return "", fmt.Errorf("empty path: %w", ErrInvalidPath)
	}
	if strings.ContainsRune(name, 0) {
		return "", fmt.Errorf("path contains NUL byte: %w", ErrInvalidPath)
	}

	candidate := name
	if filepath.IsAbs(candidate) {
		rel, err := filepath.Rel(v.rootAbs, filepath.Clean(candidate))
		if err != nil {
			return "", fmt.Errorf("resolve path %q relative to root: %w", name, ErrInvalidPath)
		}
		candidate = rel
	}

	// Normalize to forward-slash relative path for os.Root.
	cleaned := path.Clean(filepath.ToSlash(candidate))
	if cleaned == "." || cleaned == "/" || strings.HasPrefix(cleaned, "/") || cleaned == ".." || strings.HasPrefix(cleaned, "../") {
		return "", fmt.Errorf("path %q escapes root directory: %w", name, ErrInvalidPath)
	}
	return cleaned, nil
}

// FullPathname implements [vfs.VFS].
func (v *encryptedVFS) FullPathname(name string) (string, error) {
	if v.closed.Load() {
		return "", ErrClosed
	}
	return v.sanitizeRelPath(name)
}

// Access implements [vfs.VFS].
func (v *encryptedVFS) Access(name string, flags vfs.AccessFlag) (bool, error) {
	if v.closed.Load() {
		return false, ErrClosed
	}
	rel, err := v.sanitizeRelPath(name)
	if err != nil {
		return false, err
	}

	if _, err = v.root.Stat(rel); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return false, nil
		}
		return false, err
	}

	var openFlag int
	switch flags {
	case vfs.AccessExists:
		return true, nil
	case vfs.AccessRead:
		openFlag = os.O_RDONLY
	case vfs.AccessReadWrite:
		openFlag = os.O_RDWR
	default:
		return false, nil
	}

	f, openErr := v.root.OpenFile(rel, openFlag, 0)
	if openErr != nil {
		if errors.Is(openErr, fs.ErrPermission) || errors.Is(openErr, fs.ErrNotExist) {
			return false, nil
		}
		return false, openErr
	}
	if closeErr := f.Close(); closeErr != nil {
		return false, closeErr
	}
	return true, nil
}

// Delete implements [vfs.VFS].
func (v *encryptedVFS) Delete(name string, syncDir bool) error {
	if v.closed.Load() {
		return ErrClosed
	}
	rel, err := v.sanitizeRelPath(name)
	if err != nil {
		return err
	}

	pathMu := v.lockFor(rel)
	pathMu.Lock()
	defer pathMu.Unlock()

	if err = v.root.Remove(rel); err != nil {
		return err
	}
	if syncDir {
		dirRel := path.Dir(rel)
		dirFile, openErr := v.root.Open(dirRel)
		if openErr != nil {
			return openErr
		}
		syncErr := dirFile.Sync()
		closeErr := dirFile.Close()
		if syncErr != nil {
			return syncErr
		}
		if closeErr != nil {
			return closeErr
		}
	}
	return nil
}

// Open implements [vfs.VFS].
func (v *encryptedVFS) Open(name string, flags vfs.OpenFlag) (vfs.File, vfs.OpenFlag, error) {
	if v.closed.Load() {
		return nil, 0, ErrClosed
	}
	rel, err := v.sanitizeRelPath(name)
	if err != nil {
		return nil, 0, err
	}

	osFlags := 0
	outFlags := flags
	readOnly := false

	switch {
	case flags&vfs.OpenReadWrite != 0:
		osFlags = os.O_RDWR
	default:
		osFlags = os.O_RDONLY
		readOnly = true
		outFlags = vfs.OpenReadOnly
	}
	if flags&vfs.OpenCreate != 0 && !readOnly {
		osFlags |= os.O_CREATE
	}
	if flags&vfs.OpenExclusive != 0 && flags&vfs.OpenCreate != 0 && !readOnly {
		osFlags |= os.O_EXCL
	}

	pathMu := v.lockFor(rel)
	pathMu.Lock()
	defer pathMu.Unlock()

	f, err := v.root.OpenFile(rel, osFlags, sqliteFileMode)
	if err != nil {
		// Per SQLite VFS contract, fall back to read-only if RW open fails with
		// permission error and OpenCreate was not requested.
		if !readOnly && flags&vfs.OpenCreate == 0 && errors.Is(err, fs.ErrPermission) {
			f, err = v.root.OpenFile(rel, os.O_RDONLY, 0)
			if err != nil {
				return nil, 0, err
			}
			readOnly = true
			outFlags = vfs.OpenReadOnly
		} else {
			return nil, 0, err
		}
	}

	base := baseFile{
		file:          f,
		pathMu:        pathMu,
		root:          v.root,
		relPath:       rel,
		deleteOnClose: flags&vfs.OpenDeleteOnClose != 0,
		readOnly:      readOnly,
	}

	if flags&vfs.OpenMainDB != 0 {
		pc := &pageCipher{
			prk:      v.prk,
			scope:    v.scope,
			pageSize: v.pageSize,
		}
		mf := &mainDBFile{
			baseFile: base,
			cipher:   pc,
		}
		size, statErr := mf.diskSizeLocked()
		if statErr != nil {
			if closeErr := f.Close(); closeErr != nil {
				return nil, 0, errors.Join(statErr, closeErr)
			}
			return nil, 0, statErr
		}
		if size == 0 && !readOnly {
			// Initialize brand-new main databases with an encrypted Page 1 that
			// declares reserve_bytes = 28 so SQLite reserves 28 bytes on every
			// page from the very first write.
			if initErr := mf.writePageLocked(0, buildEmptyReservedPage1(v.pageSize)); initErr != nil {
				if closeErr := f.Close(); closeErr != nil {
					return nil, 0, errors.Join(initErr, closeErr)
				}
				return nil, 0, initErr
			}
		}
		return mf, outFlags, nil
	}

	kind := auxKindJournal
	switch {
	case flags&vfs.OpenWAL != 0:
		kind = auxKindWAL
	case flags&vfs.OpenSuperJournal != 0:
		kind = auxKindSuperJournal
	case flags&vfs.OpenMainJournal != 0:
		kind = auxKindJournal
	}

	bf := &blockFile{
		baseFile: base,
		cipher: &auxCipher{
			prk:   v.prk,
			scope: v.scope,
			kind:  kind,
		},
	}
	return bf, outFlags, nil
}

// baseFile holds the OS file handle, per-path lock, and shared Sync/Close
// lifecycle methods embedded by both encrypted main DB and auxiliary files.
type baseFile struct {
	file          *os.File
	pathMu        *sync.RWMutex
	root          *os.Root
	relPath       string
	deleteOnClose bool
	readOnly      bool
}

func (f *baseFile) Sync(_ vfs.SyncFlag) error {
	f.pathMu.Lock()
	defer f.pathMu.Unlock()
	return f.file.Sync()
}

func (f *baseFile) Close() error {
	f.pathMu.Lock()
	defer f.pathMu.Unlock()

	closeErr := f.file.Close()
	if f.deleteOnClose && f.root != nil && f.relPath != "" {
		if rmErr := f.root.Remove(f.relPath); rmErr != nil && !errors.Is(rmErr, os.ErrNotExist) && closeErr == nil {
			closeErr = rmErr
		}
	}
	return closeErr
}

// Registration represents an active encrypted SQLite VFS registered via
// modernc.org/sqlite/vfs.Register.
//
// Close every [*sql.DB] opened through Registration before calling
// [Registration.Close]. Registration is safe for concurrent use.
type Registration struct {
	name    string
	fs      *vfs.FS
	evfs    *encryptedVFS
	closeMu sync.Mutex
}

// Register creates and registers a pure-Go encrypting SQLite VFS confined to
// rootDir using dek (exactly 32 bytes / 256 bits) and optional [Option]
// settings (ADR-0024 §5.2).
//
// Always defer [Registration.Close] after closing all [*sql.DB] handles opened
// against the returned registration so the VFS is unregistered and key material
// is wiped from memory.
func Register(rootDir string, dek []byte, opts ...Option) (*Registration, error) {
	if strings.TrimSpace(rootDir) == "" {
		return nil, fmt.Errorf("root directory must not be empty: %w", ErrInvalidPath)
	}
	if len(dek) != ppcrypto.DEKSize {
		return nil, fmt.Errorf("sqlitevfs dek length %d must equal %d: %w", len(dek), ppcrypto.DEKSize, ErrInvalidKey)
	}

	cfg := vfsConfig{
		scope:    defaultScope,
		pageSize: DefaultPageSize,
	}
	for _, opt := range opts {
		if opt == nil {
			continue
		}
		if err := opt(&cfg); err != nil {
			return nil, err
		}
	}

	rootAbs, err := filepath.Abs(rootDir)
	if err != nil {
		return nil, fmt.Errorf("resolve root directory %q: %w", rootDir, ErrInvalidPath)
	}
	root, err := os.OpenRoot(rootAbs)
	if err != nil {
		return nil, fmt.Errorf("open root directory %q: %w", rootDir, ErrInvalidPath)
	}

	prk, err := hkdf.Extract(sha512.New384, dek, nil)
	if err != nil {
		if closeErr := root.Close(); closeErr != nil {
			return nil, errors.Join(err, closeErr)
		}
		return nil, fmt.Errorf("extract sqlitevfs hkdf prk: %w", err)
	}

	evfs := &encryptedVFS{
		root:      root,
		rootAbs:   rootAbs,
		prk:       prk,
		scope:     cfg.scope,
		pageSize:  cfg.pageSize,
		pathLocks: make(map[string]*sync.RWMutex),
	}

	vfsName, vfsFS, err := vfs.Register(evfs)
	if err != nil {
		ppcrypto.ZeroBytes(prk)
		if closeErr := root.Close(); closeErr != nil {
			return nil, errors.Join(err, closeErr)
		}
		return nil, fmt.Errorf("register modernc sqlite vfs: %w", err)
	}

	return &Registration{
		name: vfsName,
		fs:   vfsFS,
		evfs: evfs,
	}, nil
}

// Name returns the process-global SQLite VFS name to pass in a DSN query
// parameter (?vfs=<name>).
func (r *Registration) Name() string {
	if r == nil {
		return ""
	}
	return r.name
}

// DSN constructs a validated SQLite URI DSN targeting filename inside the
// registration's confined root directory.
func (r *Registration) DSN(filename string, readOnly bool) (string, error) {
	if r == nil || r.evfs == nil || r.evfs.closed.Load() {
		return "", ErrClosed
	}
	rel, err := r.evfs.sanitizeRelPath(filename)
	if err != nil {
		return "", err
	}
	q := url.Values{}
	q.Set("vfs", r.name)
	if readOnly {
		q.Set("mode", "ro")
	}
	return "file:" + rel + "?" + q.Encode(), nil
}

// OpenDB opens filename through r's encrypted SQLite VFS, configures exclusive
// WAL mode (when enabled, default true) and busy_timeout, and verifies the
// database header page size before returning the ready [*sql.DB].
func (r *Registration) OpenDB(ctx context.Context, filename string, opts ...OpenOption) (*sql.DB, error) {
	if r == nil || r.evfs == nil || r.evfs.closed.Load() {
		return nil, ErrClosed
	}
	cfg := openConfig{
		walMode:     true,
		busyTimeout: defaultBusyTimeout,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}

	dsn, err := r.DSN(filename, cfg.readOnly)
	if err != nil {
		return nil, err
	}

	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open encrypted sqlite db %q: %w", filename, err)
	}

	// modernc.org/sqlite/vfs has no shared memory, so WAL mode requires
	// PRAGMA locking_mode=EXCLUSIVE on a single-connection pool.
	if cfg.walMode {
		db.SetMaxOpenConns(1)
	}

	if err = configureConnection(ctx, db, cfg, r.evfs.pageSize); err != nil {
		if closeErr := db.Close(); closeErr != nil {
			return nil, errors.Join(err, closeErr)
		}
		return nil, err
	}
	return db, nil
}

func configureConnection(ctx context.Context, db *sql.DB, cfg openConfig, expectedPageSize int) error {
	if cfg.busyTimeout > 0 {
		ms := cfg.busyTimeout.Milliseconds()
		if _, err := db.ExecContext(ctx, fmt.Sprintf("PRAGMA busy_timeout = %d;", ms)); err != nil {
			return fmt.Errorf("set busy_timeout: %w", err)
		}
	}

	if cfg.walMode {
		if _, err := db.ExecContext(ctx, "PRAGMA locking_mode = EXCLUSIVE;"); err != nil {
			return fmt.Errorf("set locking_mode=EXCLUSIVE: %w", err)
		}
		if !cfg.readOnly {
			var mode string
			if err := db.QueryRowContext(ctx, "PRAGMA journal_mode = WAL;").Scan(&mode); err != nil {
				return fmt.Errorf("set journal_mode=WAL: %w", err)
			}
			if !strings.EqualFold(mode, "wal") {
				return fmt.Errorf("expected journal_mode=wal, got %q", mode)
			}
		}
	}

	var gotPageSize int
	if err := db.QueryRowContext(ctx, "PRAGMA page_size;").Scan(&gotPageSize); err != nil {
		return fmt.Errorf("verify encrypted sqlite page_size: %w", err)
	}
	if gotPageSize != expectedPageSize {
		return fmt.Errorf("sqlite page_size=%d does not match vfs page_size=%d: %w", gotPageSize, expectedPageSize, ErrInvalidPageSize)
	}
	return nil
}

// CheckpointAndClose flushes and truncates the encrypted WAL into the main
// database via PRAGMA wal_checkpoint(TRUNCATE) and closes db cleanly—matching
// PrincessPink's Eco Modus SIGTERM drain and Azure Blob ppenc-stream1 sealing
// sequence (ADR-0018, ADR-0024 §5.2).
func (r *Registration) CheckpointAndClose(ctx context.Context, db *sql.DB) error {
	if db == nil {
		return nil
	}
	var busy, logPages, checkpointed int
	ckptErr := db.QueryRowContext(ctx, "PRAGMA wal_checkpoint(TRUNCATE);").Scan(&busy, &logPages, &checkpointed)
	closeErr := db.Close()
	if ckptErr != nil {
		if closeErr != nil {
			return errors.Join(fmt.Errorf("wal checkpoint truncate: %w", ckptErr), closeErr)
		}
		return fmt.Errorf("wal checkpoint truncate: %w", ckptErr)
	}
	if busy != 0 {
		busyErr := fmt.Errorf("wal checkpoint busy (%d frames remaining, %d checkpointed)", logPages, checkpointed)
		if closeErr != nil {
			return errors.Join(busyErr, closeErr)
		}
		return busyErr
	}
	return closeErr
}

// Close unregisters the SQLite VFS, closes the confined [os.Root], and wipes
// all key material from memory. All [*sql.DB] connections opened through r must
// be closed before calling Close; otherwise Close returns an error wrapping
// [vfs.ErrInUse] without closing the root directory or wiping keys.
func (r *Registration) Close() error {
	if r == nil {
		return nil
	}
	r.closeMu.Lock()
	defer r.closeMu.Unlock()

	if r.evfs.closed.Load() {
		return nil
	}

	if err := r.fs.Close(); err != nil {
		return fmt.Errorf("unregister encrypted sqlite vfs %q: %w", r.name, err)
	}

	r.evfs.closed.Store(true)
	ppcrypto.ZeroBytes(r.evfs.prk)
	if err := r.evfs.root.Close(); err != nil {
		return fmt.Errorf("close sqlitevfs root: %w", err)
	}
	return nil
}
