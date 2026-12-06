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
	auxBlockSize      = 4096
	auxDiskSlotSize   = auxBlockSize + gcmNonceSize + gcmTagSize // 4096 + 12 + 16 = 4124
	auxHeaderSize     = 64                                       // magic (8) + nonce (12) + ct (28) + tag (16)
	auxHeaderPlainLen = 28                                       // ver (2) + blockSize (4) + logicalSize (8) + fileSalt (14)
	auxFileSaltSize   = 14
	auxFormatVersion  = uint16(1)
)

type auxFileKind string

const (
	auxKindWAL          auxFileKind = "wal"
	auxKindJournal      auxFileKind = "journal"
	auxKindSuperJournal auxFileKind = "superjournal"
)

func (k auxFileKind) magic() [8]byte {
	switch k {
	case auxKindWAL:
		return [8]byte{'P', 'P', 'W', 'A', 'L', '0', '0', '1'}
	case auxKindJournal:
		return [8]byte{'P', 'P', 'J', 'R', 'N', '0', '0', '1'}
	default:
		return [8]byte{'P', 'P', 'S', 'J', 'R', '0', '0', '1'}
	}
}

type auxHeader struct {
	logicalSize int64
	salt        [auxFileSaltSize]byte
}

type auxCipher struct {
	prk   []byte
	scope string
	kind  auxFileKind
}

func (c *auxCipher) deriveHeaderAEAD() (cipher.AEAD, error) {
	info := "princesspink:v1:sqlitevfs:auxhdr:" + c.scope + ":" + string(c.kind)
	key, err := hkdf.Expand(sha512.New384, c.prk, info, ppcrypto.DEKSize)
	if err != nil {
		return nil, fmt.Errorf("derive aux header key (%s): %w", c.kind, err)
	}
	defer ppcrypto.ZeroBytes(key)

	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("init aux header aes-256: %w", err)
	}
	return cipher.NewGCM(block)
}

func (c *auxCipher) deriveBlockAEAD(salt [auxFileSaltSize]byte, blockIdx int64) (cipher.AEAD, error) {
	masterInfo := "princesspink:v1:sqlitevfs:auxmaster:" + c.scope + ":" + string(c.kind)
	auxMaster, err := hkdf.Expand(sha512.New384, c.prk, masterInfo, ppcrypto.DEKSize)
	if err != nil {
		return nil, fmt.Errorf("derive aux master key (%s): %w", c.kind, err)
	}
	defer ppcrypto.ZeroBytes(auxMaster)

	blockInfo := "princesspink:v1:sqlitevfs:auxblk:" + c.scope + ":" + string(c.kind) + ":" + strconv.FormatInt(blockIdx, 10)
	blockKey, err := hkdf.Key(sha512.New384, auxMaster, salt[:], blockInfo, ppcrypto.DEKSize)
	if err != nil {
		return nil, fmt.Errorf("derive aux block %d key: %w", blockIdx, err)
	}
	defer ppcrypto.ZeroBytes(blockKey)

	block, err := aes.NewCipher(blockKey)
	if err != nil {
		return nil, fmt.Errorf("init aux block aes-256: %w", err)
	}
	return cipher.NewGCM(block)
}

func (c *auxCipher) headerAAD(magic [8]byte) []byte {
	return []byte("sqlitevfs:v1:auxhdr|" + string(magic[:]) + "|" + c.scope + "|" + string(c.kind))
}

func (c *auxCipher) blockAAD(salt [auxFileSaltSize]byte, blockIdx int64) []byte {
	prefix := "sqlitevfs:v1:auxblk|" + c.scope + "|" + string(c.kind) + "|blk=" + strconv.FormatInt(blockIdx, 10) + "|salt="
	out := make([]byte, len(prefix)+len(salt))
	copy(out, prefix)
	copy(out[len(prefix):], salt[:])
	return out
}

func (c *auxCipher) encodeHeader(hdr auxHeader) ([auxHeaderSize]byte, error) {
	var raw [auxHeaderSize]byte
	if hdr.logicalSize < 0 {
		return raw, fmt.Errorf("negative logical size %d", hdr.logicalSize)
	}
	aead, err := c.deriveHeaderAEAD()
	if err != nil {
		return raw, err
	}

	magic := c.kind.magic()
	var nonce [gcmNonceSize]byte
	if _, err = rand.Read(nonce[:]); err != nil {
		return raw, fmt.Errorf("generate aux header nonce: %w", err)
	}

	var plain [auxHeaderPlainLen]byte
	binary.BigEndian.PutUint16(plain[0:2], auxFormatVersion)
	binary.BigEndian.PutUint32(plain[2:6], auxBlockSize)
	binary.BigEndian.PutUint64(plain[6:14], uint64(hdr.logicalSize))
	copy(plain[14:28], hdr.salt[:])

	sealed := aead.Seal(nil, nonce[:], plain[:], c.headerAAD(magic))
	copy(raw[0:8], magic[:])
	copy(raw[8:20], nonce[:])
	copy(raw[20:64], sealed)
	return raw, nil
}

func (c *auxCipher) decodeHeader(raw []byte) (auxHeader, error) {
	if len(raw) != auxHeaderSize {
		return auxHeader{}, fmt.Errorf("aux header length %d != %d: %w", len(raw), auxHeaderSize, ErrPageTampered)
	}
	expectedMagic := c.kind.magic()
	for i := range expectedMagic {
		if raw[i] != expectedMagic[i] {
			return auxHeader{}, fmt.Errorf("invalid aux header magic for %s: %w", c.kind, ErrPageTampered)
		}
	}

	aead, err := c.deriveHeaderAEAD()
	if err != nil {
		return auxHeader{}, err
	}

	plain, err := aead.Open(nil, raw[8:20], raw[20:64], c.headerAAD(expectedMagic))
	if err != nil {
		return auxHeader{}, fmt.Errorf("authenticate aux header (%s): %w", c.kind, ErrPageTampered)
	}
	if len(plain) != auxHeaderPlainLen {
		return auxHeader{}, fmt.Errorf("unexpected aux header plaintext size %d: %w", len(plain), ErrPageTampered)
	}
	if binary.BigEndian.Uint16(plain[0:2]) != auxFormatVersion {
		return auxHeader{}, fmt.Errorf("unsupported aux format version: %w", ErrPageTampered)
	}
	if binary.BigEndian.Uint32(plain[2:6]) != auxBlockSize {
		return auxHeader{}, fmt.Errorf("unsupported aux block size: %w", ErrPageTampered)
	}
	logicalSizeU64 := binary.BigEndian.Uint64(plain[6:14])
	if logicalSizeU64 > uint64(1<<62) {
		return auxHeader{}, fmt.Errorf("aux logical size overflow: %w", ErrPageTampered)
	}

	var hdr auxHeader
	hdr.logicalSize = int64(logicalSizeU64)
	copy(hdr.salt[:], plain[14:28])
	return hdr, nil
}

func (c *auxCipher) encryptBlock(salt [auxFileSaltSize]byte, blockIdx int64, plainBlock []byte) ([]byte, error) {
	if len(plainBlock) != auxBlockSize {
		return nil, fmt.Errorf("aux block length %d != %d", len(plainBlock), auxBlockSize)
	}
	aead, err := c.deriveBlockAEAD(salt, blockIdx)
	if err != nil {
		return nil, err
	}
	var nonce [gcmNonceSize]byte
	if _, err = rand.Read(nonce[:]); err != nil {
		return nil, fmt.Errorf("generate aux block %d nonce: %w", blockIdx, err)
	}
	sealed := aead.Seal(nil, nonce[:], plainBlock, c.blockAAD(salt, blockIdx))
	slot := make([]byte, auxDiskSlotSize)
	copy(slot[:auxBlockSize], sealed[:auxBlockSize])
	copy(slot[auxBlockSize:auxBlockSize+gcmNonceSize], nonce[:])
	copy(slot[auxBlockSize+gcmNonceSize:], sealed[auxBlockSize:])
	return slot, nil
}

func (c *auxCipher) decryptBlock(salt [auxFileSaltSize]byte, blockIdx int64, slot []byte) ([]byte, error) {
	if len(slot) != auxDiskSlotSize {
		return nil, fmt.Errorf("aux block slot length %d != %d: %w", len(slot), auxDiskSlotSize, ErrPageTampered)
	}
	aead, err := c.deriveBlockAEAD(salt, blockIdx)
	if err != nil {
		return nil, err
	}
	nonce := slot[auxBlockSize : auxBlockSize+gcmNonceSize]
	ctWithTag := make([]byte, auxBlockSize+gcmTagSize)
	copy(ctWithTag[:auxBlockSize], slot[:auxBlockSize])
	copy(ctWithTag[auxBlockSize:], slot[auxBlockSize+gcmNonceSize:])

	plain, err := aead.Open(nil, nonce, ctWithTag, c.blockAAD(salt, blockIdx))
	if err != nil {
		return nil, fmt.Errorf("authenticate aux block %d (%s): %w", blockIdx, c.kind, ErrPageTampered)
	}
	return plain, nil
}

// blockFile implements [vfs.File] for encrypted SQLite auxiliary files (-wal,
// -journal, -mj*) using 4 KiB AES-256-GCM authenticated blocks and a 64-byte
// encrypted metadata header. Zero plaintext bytes ever touch disk.
type blockFile struct {
	file          *os.File
	pathMu        *sync.RWMutex
	cipher        *auxCipher
	root          *os.Root
	relPath       string
	deleteOnClose bool
	readOnly      bool
}

func (f *blockFile) readHeaderLocked() (auxHeader, bool, error) {
	info, err := f.file.Stat()
	if err != nil {
		return auxHeader{}, false, fmt.Errorf("stat aux file (%s): %w", f.cipher.kind, err)
	}
	if info.Size() == 0 {
		return auxHeader{}, false, nil
	}
	if info.Size() < auxHeaderSize {
		return auxHeader{}, false, fmt.Errorf("truncated aux header (%d bytes): %w", info.Size(), ErrPageTampered)
	}
	var raw [auxHeaderSize]byte
	if _, err = f.file.ReadAt(raw[:], 0); err != nil {
		return auxHeader{}, false, fmt.Errorf("read aux header: %w", err)
	}
	hdr, err := f.cipher.decodeHeader(raw[:])
	if err != nil {
		return auxHeader{}, false, err
	}
	return hdr, true, nil
}

func (f *blockFile) writeHeaderLocked(hdr auxHeader) error {
	raw, err := f.cipher.encodeHeader(hdr)
	if err != nil {
		return err
	}
	n, err := f.file.WriteAt(raw[:], 0)
	if err != nil {
		return fmt.Errorf("write aux header: %w", err)
	}
	if n != auxHeaderSize {
		return fmt.Errorf("short write on aux header (%d/%d bytes)", n, auxHeaderSize)
	}
	return nil
}

func (f *blockFile) blockOffset(blockIdx int64) int64 {
	return auxHeaderSize + blockIdx*auxDiskSlotSize
}

func (f *blockFile) readBlockLocked(salt [auxFileSaltSize]byte, blockIdx int64) ([]byte, error) {
	slot := make([]byte, auxDiskSlotSize)
	n, err := f.file.ReadAt(slot, f.blockOffset(blockIdx))
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("read aux block %d: %w", blockIdx, err)
	}
	if n != auxDiskSlotSize {
		return nil, fmt.Errorf("short read on aux block %d (%d/%d bytes): %w", blockIdx, n, auxDiskSlotSize, ErrPageTampered)
	}
	return f.cipher.decryptBlock(salt, blockIdx, slot)
}

func (f *blockFile) writeBlockLocked(salt [auxFileSaltSize]byte, blockIdx int64, plainBlock []byte) error {
	slot, err := f.cipher.encryptBlock(salt, blockIdx, plainBlock)
	if err != nil {
		return err
	}
	n, err := f.file.WriteAt(slot, f.blockOffset(blockIdx))
	if err != nil {
		return fmt.Errorf("write aux block %d: %w", blockIdx, err)
	}
	if n != auxDiskSlotSize {
		return fmt.Errorf("short write on aux block %d (%d/%d bytes)", blockIdx, n, auxDiskSlotSize)
	}
	return nil
}

func blockCountForLogicalSize(logicalSize int64) int64 {
	if logicalSize <= 0 {
		return 0
	}
	return (logicalSize + auxBlockSize - 1) / auxBlockSize
}

func (f *blockFile) ReadAt(p []byte, off int64) (int, error) {
	if off < 0 {
		return 0, fmt.Errorf("negative read offset %d", off)
	}
	if len(p) == 0 {
		return 0, nil
	}

	f.pathMu.RLock()
	defer f.pathMu.RUnlock()

	hdr, exists, err := f.readHeaderLocked()
	if err != nil {
		return 0, err
	}
	if !exists || off >= hdr.logicalSize {
		return 0, io.EOF
	}

	avail := min(int64(len(p)), hdr.logicalSize-off)
	copied := int64(0)
	for copied < avail {
		pos := off + copied
		blockIdx := pos / auxBlockSize
		blockOff := pos % auxBlockSize
		take := min(auxBlockSize-blockOff, avail-copied)

		plain, readErr := f.readBlockLocked(hdr.salt, blockIdx)
		if readErr != nil {
			return int(copied), readErr
		}
		copy(p[copied:copied+take], plain[blockOff:blockOff+take])
		copied += take
	}

	if copied < int64(len(p)) {
		return int(copied), io.EOF
	}
	return int(copied), nil
}

func (f *blockFile) WriteAt(p []byte, off int64) (int, error) {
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

	hdr, exists, err := f.readHeaderLocked()
	if err != nil {
		return 0, err
	}
	if !exists {
		if _, randErr := rand.Read(hdr.salt[:]); randErr != nil {
			return 0, fmt.Errorf("generate aux file salt: %w", randErr)
		}
		hdr.logicalSize = 0
	}

	existingBlocks := blockCountForLogicalSize(hdr.logicalSize)
	firstBlock := off / auxBlockSize
	endOff := off + int64(len(p))
	lastBlock := (endOff - 1) / auxBlockSize

	// Encrypt zero-filled gap blocks if SQLite writes past current EOF.
	if firstBlock > existingBlocks {
		zeroBlock := make([]byte, auxBlockSize)
		for gapIdx := existingBlocks; gapIdx < firstBlock; gapIdx++ {
			if gapErr := f.writeBlockLocked(hdr.salt, gapIdx, zeroBlock); gapErr != nil {
				return 0, gapErr
			}
		}
		existingBlocks = firstBlock
	}

	written := int64(0)
	for blockIdx := firstBlock; blockIdx <= lastBlock; blockIdx++ {
		blockStart := blockIdx * auxBlockSize
		sliceStart := max(off, blockStart)
		sliceEnd := min(endOff, blockStart+auxBlockSize)
		segLen := sliceEnd - sliceStart

		var plain []byte
		if sliceStart == blockStart && segLen == auxBlockSize {
			plain = p[written : written+auxBlockSize]
		} else {
			if blockIdx < existingBlocks {
				var readErr error
				plain, readErr = f.readBlockLocked(hdr.salt, blockIdx)
				if readErr != nil {
					return int(written), readErr
				}
			} else {
				plain = make([]byte, auxBlockSize)
			}
			copy(plain[sliceStart-blockStart:sliceEnd-blockStart], p[written:written+segLen])
		}

		if writeErr := f.writeBlockLocked(hdr.salt, blockIdx, plain); writeErr != nil {
			return int(written), writeErr
		}
		if blockIdx >= existingBlocks {
			existingBlocks = blockIdx + 1
		}
		written += segLen
	}

	headerChanged := !exists
	if endOff > hdr.logicalSize {
		hdr.logicalSize = endOff
		headerChanged = true
	}
	if headerChanged {
		if hdrErr := f.writeHeaderLocked(hdr); hdrErr != nil {
			return int(written), hdrErr
		}
	}
	return len(p), nil
}

func (f *blockFile) Truncate(size int64) error {
	if size < 0 {
		return fmt.Errorf("negative truncate size %d", size)
	}
	if f.readOnly {
		return os.ErrPermission
	}

	f.pathMu.Lock()
	defer f.pathMu.Unlock()

	if size == 0 {
		// Truncating to 0 bytes destroys the prior fileSalt; the next write
		// mints a fresh salt so stale WAL frames cannot be replayed.
		return f.file.Truncate(0)
	}

	hdr, exists, err := f.readHeaderLocked()
	if err != nil {
		return err
	}
	if !exists {
		if _, randErr := rand.Read(hdr.salt[:]); randErr != nil {
			return fmt.Errorf("generate aux file salt: %w", randErr)
		}
		hdr.logicalSize = 0
	}

	existingBlocks := blockCountForLogicalSize(hdr.logicalSize)
	targetBlocks := blockCountForLogicalSize(size)

	if size < hdr.logicalSize {
		if rem := size % auxBlockSize; rem != 0 {
			lastIdx := targetBlocks - 1
			plain, readErr := f.readBlockLocked(hdr.salt, lastIdx)
			if readErr != nil {
				return readErr
			}
			clear(plain[rem:])
			if writeErr := f.writeBlockLocked(hdr.salt, lastIdx, plain); writeErr != nil {
				return writeErr
			}
		}
		if truncErr := f.file.Truncate(auxHeaderSize + targetBlocks*auxDiskSlotSize); truncErr != nil {
			return truncErr
		}
	} else if targetBlocks > existingBlocks {
		zeroBlock := make([]byte, auxBlockSize)
		for idx := existingBlocks; idx < targetBlocks; idx++ {
			if writeErr := f.writeBlockLocked(hdr.salt, idx, zeroBlock); writeErr != nil {
				return writeErr
			}
		}
	}

	hdr.logicalSize = size
	return f.writeHeaderLocked(hdr)
}

func (f *blockFile) Sync(_ vfs.SyncFlag) error {
	f.pathMu.Lock()
	defer f.pathMu.Unlock()
	return f.file.Sync()
}

func (f *blockFile) Size() (int64, error) {
	f.pathMu.RLock()
	defer f.pathMu.RUnlock()

	hdr, exists, err := f.readHeaderLocked()
	if err != nil {
		return 0, err
	}
	if !exists {
		return 0, nil
	}
	return hdr.logicalSize, nil
}

func (f *blockFile) Close() error {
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
