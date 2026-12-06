// SPDX-License-Identifier: BSD-3-Clause

package sqlitevfs

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha512"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"sync"

	ppcrypto "github.com/ladrost/princesspink/libs/crypto"
	"modernc.org/sqlite/vfs"
)

const (
	// DefaultPageSize is the default SQLite page size in bytes (4 KiB) used by
	// PrincessPink encrypted SQLite artifacts (ADR-0024 §5.2).
	DefaultPageSize = 4096

	// ReserveBytes is the exact number of unused reserved bytes at the end of
	// every SQLite database page holding the 12-byte AES-256-GCM nonce and
	// 16-byte authentication tag (ADR-0024 §5.2).
	ReserveBytes = 28

	gcmNonceSize = 12
	gcmTagSize   = 16

	sqliteHeaderMagic      = "SQLite format 3\x00"
	sqliteHeaderReservePos = 20
	sqliteMinPageSize      = 512
	sqliteMaxPageSize      = 65536
	sqliteDefaultVersion   = 3049000
)

func isValidPageSize(size int) bool {
	if size < sqliteMinPageSize || size > sqliteMaxPageSize {
		return false
	}
	return size&(size-1) == 0
}

// buildEmptyReservedPage1 constructs a valid minimal 1-page SQLite 3 database
// Page 1 with header byte 20 set to [ReserveBytes] (28) and an empty
// sqlite_schema leaf table B-tree header at offset 100.
//
// Initializing brand-new databases with this encrypted Page 1 ensures SQLite
// automatically sets usableSize = pageSize - 28 across all pages before any
// B-tree cells are written.
func buildEmptyReservedPage1(pageSize int) []byte {
	page := make([]byte, pageSize)
	copy(page[0:16], sqliteHeaderMagic)

	// Offset 16..17: page size big-endian uint16 (value 1 represents 65536).
	if pageSize == sqliteMaxPageSize {
		binary.BigEndian.PutUint16(page[16:18], 1)
	} else {
		page[16] = byte((pageSize >> 8) & 0xff)
		page[17] = byte(pageSize & 0xff)
	}

	page[18] = 1            // File format write version (legacy rollback).
	page[19] = 1            // File format read version (legacy rollback).
	page[20] = ReserveBytes // Reserved bytes at the end of every page (28B).
	page[21] = 64           // Max embedded payload fraction.
	page[22] = 32           // Min embedded payload fraction.
	page[23] = 32           // Leaf payload fraction.

	binary.BigEndian.PutUint32(page[24:28], 1)                     // File change counter.
	binary.BigEndian.PutUint32(page[28:32], 1)                     // Database size in pages (1).
	binary.BigEndian.PutUint32(page[44:48], 4)                     // Schema format 4.
	binary.BigEndian.PutUint32(page[56:60], 1)                     // UTF-8 encoding.
	binary.BigEndian.PutUint32(page[92:96], 1)                     // Version-valid-for number.
	binary.BigEndian.PutUint32(page[96:100], sqliteDefaultVersion) // SQLite version stamp.

	// Empty leaf table B-tree header for sqlite_schema starting at offset 100.
	usableSize := pageSize - ReserveBytes
	page[100] = 0x0d // Leaf table B-tree page flag.
	page[105] = byte((usableSize >> 8) & 0xff)
	page[106] = byte(usableSize & 0xff)

	return page
}

type pageCipher struct {
	prk      []byte
	scope    string
	pageSize int
}

func (c *pageCipher) derivePageAEAD(pageNum uint64) (cipher.AEAD, error) {
	info := "princesspink:v1:sqlitevfs:page:" + c.scope + ":" + strconv.FormatUint(pageNum, 10)
	pageKey, err := hkdf.Expand(sha512.New384, c.prk, info, ppcrypto.DEKSize)
	if err != nil {
		return nil, fmt.Errorf("derive sqlite page %d key: %w", pageNum, err)
	}
	defer ppcrypto.ZeroBytes(pageKey)

	block, err := aes.NewCipher(pageKey)
	if err != nil {
		return nil, fmt.Errorf("init aes-256 for page %d: %w", pageNum, err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("init aes-256-gcm for page %d: %w", pageNum, err)
	}
	return aead, nil
}

func (c *pageCipher) pageAAD(pageNum uint64) []byte {
	return []byte("sqlitevfs:v1:main|" + c.scope + "|page=" + strconv.FormatUint(pageNum, 10) + "|size=" + strconv.Itoa(c.pageSize) + "|reserve=" + strconv.Itoa(ReserveBytes))
}

func (c *pageCipher) encryptPage(pageNum uint64, plainPage []byte) ([]byte, error) {
	if len(plainPage) != c.pageSize {
		return nil, fmt.Errorf("page %d length %d does not match page size %d: %w", pageNum, len(plainPage), c.pageSize, ErrInvalidPageSize)
	}
	if pageNum == 1 && plainPage[sqliteHeaderReservePos] != ReserveBytes {
		return nil, fmt.Errorf("page 1 header reserve_bytes=%d, expected %d: %w", plainPage[sqliteHeaderReservePos], ReserveBytes, ErrInvalidReserveBytes)
	}

	aead, err := c.derivePageAEAD(pageNum)
	if err != nil {
		return nil, err
	}

	usable := c.pageSize - ReserveBytes
	var nonce [gcmNonceSize]byte
	if _, err = rand.Read(nonce[:]); err != nil {
		return nil, fmt.Errorf("generate page %d nonce: %w", pageNum, err)
	}

	sealed := aead.Seal(nil, nonce[:], plainPage[:usable], c.pageAAD(pageNum))
	diskPage := make([]byte, c.pageSize)
	copy(diskPage[:usable], sealed[:usable])
	copy(diskPage[usable:usable+gcmNonceSize], nonce[:])
	copy(diskPage[usable+gcmNonceSize:], sealed[usable:])
	return diskPage, nil
}

func (c *pageCipher) decryptPage(pageNum uint64, diskPage []byte) ([]byte, error) {
	if len(diskPage) != c.pageSize {
		return nil, fmt.Errorf("disk page %d length %d does not match page size %d: %w", pageNum, len(diskPage), c.pageSize, ErrPageTampered)
	}

	aead, err := c.derivePageAEAD(pageNum)
	if err != nil {
		return nil, err
	}

	usable := c.pageSize - ReserveBytes
	nonce := diskPage[usable : usable+gcmNonceSize]
	ctWithTag := make([]byte, usable+gcmTagSize)
	copy(ctWithTag[:usable], diskPage[:usable])
	copy(ctWithTag[usable:], diskPage[usable+gcmNonceSize:])

	plainUsable, err := aead.Open(nil, nonce, ctWithTag, c.pageAAD(pageNum))
	if err != nil {
		return nil, fmt.Errorf("authenticate sqlite page %d: %w", pageNum, ErrPageTampered)
	}

	plainPage := make([]byte, c.pageSize)
	copy(plainPage[:usable], plainUsable)
	return plainPage, nil
}

// mainDBFile implements [vfs.File] for an encrypted SQLite main database file.
type mainDBFile struct {
	file          *os.File
	pathMu        *sync.RWMutex
	cipher        *pageCipher
	root          *os.Root
	relPath       string
	deleteOnClose bool
	readOnly      bool
}

func (f *mainDBFile) diskSizeLocked() (int64, error) {
	info, err := f.file.Stat()
	if err != nil {
		return 0, fmt.Errorf("stat sqlite main db: %w", err)
	}
	return info.Size(), nil
}

func (f *mainDBFile) readPageLocked(pageIdx int64) ([]byte, error) {
	if pageIdx < 0 {
		return nil, fmt.Errorf("negative sqlite page index %d", pageIdx)
	}
	pageSize := int64(f.cipher.pageSize)
	diskPage := make([]byte, f.cipher.pageSize)
	n, err := f.file.ReadAt(diskPage, pageIdx*pageSize)
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("read sqlite page %d: %w", pageIdx+1, err)
	}
	if n != f.cipher.pageSize {
		return nil, fmt.Errorf("short read on sqlite page %d (%d/%d bytes): %w", pageIdx+1, n, f.cipher.pageSize, ErrPageTampered)
	}
	return f.cipher.decryptPage(uint64(pageIdx)+1, diskPage)
}

func (f *mainDBFile) writePageLocked(pageIdx int64, plainPage []byte) error {
	if pageIdx < 0 {
		return fmt.Errorf("negative sqlite page index %d", pageIdx)
	}
	diskPage, err := f.cipher.encryptPage(uint64(pageIdx)+1, plainPage)
	if err != nil {
		return err
	}
	n, err := f.file.WriteAt(diskPage, pageIdx*int64(f.cipher.pageSize))
	if err != nil {
		return fmt.Errorf("write sqlite page %d: %w", pageIdx+1, err)
	}
	if n != len(diskPage) {
		return fmt.Errorf("short write on sqlite page %d (%d/%d bytes)", pageIdx+1, n, len(diskPage))
	}
	return nil
}

func (f *mainDBFile) ReadAt(p []byte, off int64) (int, error) {
	if off < 0 {
		return 0, fmt.Errorf("negative read offset %d", off)
	}
	if len(p) == 0 {
		return 0, nil
	}

	f.pathMu.RLock()
	defer f.pathMu.RUnlock()

	diskSize, err := f.diskSizeLocked()
	if err != nil {
		return 0, err
	}
	pageSize := int64(f.cipher.pageSize)
	if diskSize == 0 || off >= diskSize {
		return 0, io.EOF
	}
	if diskSize%pageSize != 0 {
		return 0, fmt.Errorf("sqlite main db size %d is not a multiple of page size %d: %w", diskSize, pageSize, ErrPageTampered)
	}

	avail := min(int64(len(p)), diskSize-off)
	copied := int64(0)
	for copied < avail {
		pos := off + copied
		pageIdx := pos / pageSize
		pageOff := pos % pageSize
		take := min(pageSize-pageOff, avail-copied)

		plainPage, readErr := f.readPageLocked(pageIdx)
		if readErr != nil {
			return int(copied), readErr
		}
		copy(p[copied:copied+take], plainPage[pageOff:pageOff+take])
		copied += take
	}

	if copied < int64(len(p)) {
		return int(copied), io.EOF
	}
	return int(copied), nil
}

func (f *mainDBFile) WriteAt(p []byte, off int64) (int, error) {
	if off < 0 {
		return 0, fmt.Errorf("negative write offset %d", off)
	}
	if f.readOnly {
		return 0, os.ErrPermission
	}
	if len(p) == 0 {
		return 0, nil
	}

	f.pathMu.Lock()
	defer f.pathMu.Unlock()

	diskSize, err := f.diskSizeLocked()
	if err != nil {
		return 0, err
	}
	pageSize := int64(f.cipher.pageSize)
	if diskSize%pageSize != 0 {
		return 0, fmt.Errorf("sqlite main db size %d is not a multiple of page size %d: %w", diskSize, pageSize, ErrPageTampered)
	}
	existingPages := diskSize / pageSize

	firstPage := off / pageSize
	endOff := off + int64(len(p))
	lastPage := (endOff - 1) / pageSize

	// Encrypt zero-filled gap pages if SQLite extends the database sparsely.
	if firstPage > existingPages {
		zeroPage := make([]byte, f.cipher.pageSize)
		for gapIdx := existingPages; gapIdx < firstPage; gapIdx++ {
			if gapIdx == 0 {
				if initErr := f.writePageLocked(0, buildEmptyReservedPage1(f.cipher.pageSize)); initErr != nil {
					return 0, initErr
				}
				continue
			}
			if gapErr := f.writePageLocked(gapIdx, zeroPage); gapErr != nil {
				return 0, gapErr
			}
		}
		existingPages = firstPage
	}

	written := int64(0)
	for pageIdx := firstPage; pageIdx <= lastPage; pageIdx++ {
		pageStart := pageIdx * pageSize
		sliceStart := max(off, pageStart)
		sliceEnd := min(endOff, pageStart+pageSize)
		segLen := sliceEnd - sliceStart

		var plainPage []byte
		if sliceStart == pageStart && segLen == pageSize {
			plainPage = p[written : written+pageSize]
		} else {
			if pageIdx < existingPages {
				var readErr error
				plainPage, readErr = f.readPageLocked(pageIdx)
				if readErr != nil {
					return int(written), readErr
				}
			} else {
				plainPage = make([]byte, f.cipher.pageSize)
			}
			copy(plainPage[sliceStart-pageStart:sliceEnd-pageStart], p[written:written+segLen])
		}

		if writeErr := f.writePageLocked(pageIdx, plainPage); writeErr != nil {
			return int(written), writeErr
		}
		if pageIdx >= existingPages {
			existingPages = pageIdx + 1
		}
		written += segLen
	}

	return len(p), nil
}

func (f *mainDBFile) Truncate(size int64) error {
	if size < 0 {
		return fmt.Errorf("negative truncate size %d", size)
	}
	if f.readOnly {
		return os.ErrPermission
	}

	f.pathMu.Lock()
	defer f.pathMu.Unlock()

	if size == 0 {
		return f.file.Truncate(0)
	}
	pageSize := int64(f.cipher.pageSize)
	if size%pageSize != 0 {
		return fmt.Errorf("sqlite main db truncate size %d not aligned to page size %d: %w", size, pageSize, ErrInvalidPageSize)
	}
	return f.file.Truncate(size)
}

func (f *mainDBFile) Sync(_ vfs.SyncFlag) error {
	f.pathMu.Lock()
	defer f.pathMu.Unlock()
	return f.file.Sync()
}

func (f *mainDBFile) Size() (int64, error) {
	f.pathMu.RLock()
	defer f.pathMu.RUnlock()
	return f.diskSizeLocked()
}

func (f *mainDBFile) Close() error {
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
