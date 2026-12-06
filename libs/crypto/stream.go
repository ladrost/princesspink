// SPDX-License-Identifier: BSD-3-Clause

package crypto

import (
	"bytes"
	"context"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha512"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
)

const (
	// StreamVersion is the current binary format version of ppenc-stream1.
	StreamVersion uint8 = 0x01

	// StreamHeaderSize is the fixed byte length of the ppenc-stream1 header:
	// magic (8B) + version (1B) + algorithm (1B) + reserved (2B) +
	// chunk_size (4B) + stream_salt (16B).
	StreamHeaderSize = 32

	// DefaultStreamChunkSize is the default plaintext chunk size (64 KiB) for
	// ppenc-stream1 Blob artifact streams (ADR-0024 §5.2).
	DefaultStreamChunkSize = 64 * 1024

	// MinStreamChunkSize is the minimum configurable chunk size (1 KiB).
	MinStreamChunkSize = 1024

	// MaxStreamChunkSize is the maximum configurable chunk size (1 MiB) bounded
	// to prevent memory exhaustion on untrusted stream headers.
	MaxStreamChunkSize = 1024 * 1024

	streamSaltSize       = 16
	streamChunkFrameHdr  = 5 // flags (1B) + plainLen (4B uint32 BE)
	streamFlagNonFinal   = byte(0x00)
	streamFlagFinal      = byte(0x01)
	streamHKDFInfo       = "princesspink:v1:ppenc-stream1"
	streamChunkAADPrefix = StreamHeaderSize + 8 + 1 + 4 // header + chunkIndex + flags + plainLen
)

var streamMagic = [8]byte{'P', 'P', 'S', 'T', 'R', 'M', '0', '1'}

// StreamHeader contains the parsed metadata from the 32-byte leading header of
// a ppenc-stream1 encrypted stream.
type StreamHeader struct {
	// Version is the ppenc-stream wire format version (currently [StreamVersion]).
	Version uint8

	// Algorithm is the symmetric AEAD cipher used for every chunk.
	Algorithm Algorithm

	// ChunkSize is the maximum plaintext byte count per authenticated chunk.
	ChunkSize int

	// Salt is the unique 16-byte per-stream salt used to derive the stream's
	// HKDF-SHA-384 subkey and isolate chunks across streams.
	Salt [streamSaltSize]byte
}

type streamConfig struct {
	alg       Algorithm
	chunkSize int
}

// StreamOption configures optional parameters for [SealStream] and
// [SealStreamBytes].
type StreamOption func(*streamConfig) error

// WithStreamAlgorithm selects the symmetric AEAD cipher for ppenc-stream1
// encryption (default [AlgAES256GCM]).
func WithStreamAlgorithm(alg Algorithm) StreamOption {
	return func(cfg *streamConfig) error {
		if !alg.Valid() {
			return fmt.Errorf("unsupported stream algorithm 0x%02x: %w", uint8(alg), ErrInvalidAlgorithm)
		}
		cfg.alg = alg
		return nil
	}
}

// WithStreamChunkSize sets the plaintext chunk size in bytes within
// [[MinStreamChunkSize], [MaxStreamChunkSize]] (default
// [DefaultStreamChunkSize] = 64 KiB).
func WithStreamChunkSize(chunkSize int) StreamOption {
	return func(cfg *streamConfig) error {
		if chunkSize < MinStreamChunkSize || chunkSize > MaxStreamChunkSize {
			return fmt.Errorf("stream chunk size %d out of range [%d,%d]: %w", chunkSize, MinStreamChunkSize, MaxStreamChunkSize, ErrInvalidStream)
		}
		cfg.chunkSize = chunkSize
		return nil
	}
}

// InspectStreamHeader parses and validates a 32-byte ppenc-stream1 header
// prefix without decrypting any chunks.
func InspectStreamHeader(raw []byte) (StreamHeader, error) {
	if len(raw) < StreamHeaderSize {
		return StreamHeader{}, fmt.Errorf("stream header length %d shorter than %d: %w", len(raw), StreamHeaderSize, ErrInvalidStream)
	}
	for i := range streamMagic {
		if raw[i] != streamMagic[i] {
			return StreamHeader{}, fmt.Errorf("invalid ppenc-stream1 magic bytes: %w", ErrInvalidStream)
		}
	}
	ver := raw[8]
	if ver != StreamVersion {
		return StreamHeader{}, fmt.Errorf("unsupported ppenc-stream version %d: %w", ver, ErrInvalidStream)
	}
	alg := Algorithm(raw[9])
	if !alg.Valid() {
		return StreamHeader{}, fmt.Errorf("unsupported ppenc-stream algorithm 0x%02x: %w", raw[9], ErrInvalidStream)
	}
	if raw[10] != 0 || raw[11] != 0 {
		return StreamHeader{}, fmt.Errorf("non-zero reserved bytes in ppenc-stream1 header: %w", ErrInvalidStream)
	}
	chunkSizeU32 := binary.BigEndian.Uint32(raw[12:16])
	if chunkSizeU32 < MinStreamChunkSize || chunkSizeU32 > MaxStreamChunkSize {
		return StreamHeader{}, fmt.Errorf("ppenc-stream1 chunk size %d out of range [%d,%d]: %w", chunkSizeU32, MinStreamChunkSize, MaxStreamChunkSize, ErrInvalidStream)
	}

	var hdr StreamHeader
	hdr.Version = ver
	hdr.Algorithm = alg
	hdr.ChunkSize = int(chunkSizeU32)
	copy(hdr.Salt[:], raw[16:32])
	return hdr, nil
}

// SealStream encrypts src into dst using the authenticated chunked AEAD format
// ppenc-stream1 (default 64 KiB chunks, per-chunk CSPRNG nonces, HKDF-SHA-384
// per-stream subkey, and chunk-index + final-flag AAD preventing reordering,
// splicing, or truncation; ADR-0024 §5.2).
//
// The dek must be exactly [DEKSize] (32) bytes. Caller aad binds external
// artifact coordinates (for example "egg_reserve|<character_uuid>") into every
// chunk. SealStream returns the total number of ciphertext bytes written to dst.
func SealStream(ctx context.Context, dst io.Writer, src io.Reader, dek, aad []byte, opts ...StreamOption) (int64, error) {
	if dst == nil || src == nil {
		return 0, fmt.Errorf("stream reader and writer must not be nil: %w", ErrInvalidStream)
	}
	if len(dek) != DEKSize {
		return 0, fmt.Errorf("stream dek length %d must equal %d: %w", len(dek), DEKSize, ErrInvalidKey)
	}

	cfg := streamConfig{
		alg:       AlgAES256GCM,
		chunkSize: DefaultStreamChunkSize,
	}
	for _, opt := range opts {
		if opt == nil {
			continue
		}
		if err := opt(&cfg); err != nil {
			return 0, err
		}
	}

	var salt [streamSaltSize]byte
	if _, err := rand.Read(salt[:]); err != nil {
		return 0, fmt.Errorf("generate stream salt: %w", err)
	}

	streamKey, err := hkdf.Key(sha512.New384, dek, salt[:], streamHKDFInfo, DEKSize)
	if err != nil {
		return 0, fmt.Errorf("derive stream subkey: %w", err)
	}
	defer ZeroBytes(streamKey)

	aead, err := newAEAD(cfg.alg, streamKey)
	if err != nil {
		return 0, err
	}

	var hdr [StreamHeaderSize]byte
	copy(hdr[0:8], streamMagic[:])
	hdr[8] = StreamVersion
	hdr[9] = uint8(cfg.alg)
	hdr[10] = 0
	hdr[11] = 0
	hdr[12] = byte((cfg.chunkSize >> 24) & 0xff)
	hdr[13] = byte((cfg.chunkSize >> 16) & 0xff)
	hdr[14] = byte((cfg.chunkSize >> 8) & 0xff)
	hdr[15] = byte(cfg.chunkSize & 0xff)
	copy(hdr[16:32], salt[:])

	var totalWritten int64
	nHdr, err := dst.Write(hdr[:])
	totalWritten += int64(nHdr)
	if err != nil {
		return totalWritten, fmt.Errorf("write ppenc-stream1 header: %w", err)
	}

	nonceSize := aead.NonceSize()
	// Allocate one extra byte for 1-byte lookahead so exact multiples of
	// chunkSize emit their last payload chunk directly with streamFlagFinal.
	readBuf := make([]byte, cfg.chunkSize+1)
	frameBuf := make([]byte, 0, streamChunkFrameHdr+nonceSize+cfg.chunkSize+AEADTagSize)
	nonceBuf := make([]byte, nonceSize)
	chunkAAD := make([]byte, streamChunkAADPrefix+len(aad))
	copy(chunkAAD[:StreamHeaderSize], hdr[:])
	copy(chunkAAD[streamChunkAADPrefix:], aad)

	buffered := 0
	var chunkIndex uint64

	for {
		if ctx != nil {
			if ctxErr := ctx.Err(); ctxErr != nil {
				return totalWritten, fmt.Errorf("seal stream canceled: %w", ctxErr)
			}
		}

		// Fill up to chunkSize+1 bytes so we know whether more plaintext follows.
		eof := false
		for buffered < cfg.chunkSize+1 {
			n, readErr := src.Read(readBuf[buffered : cfg.chunkSize+1])
			buffered += n
			if readErr != nil {
				if errors.Is(readErr, io.EOF) {
					eof = true
					break
				}
				return totalWritten, fmt.Errorf("read stream plaintext: %w", readErr)
			}
		}

		var (
			plainLen int
			flag     byte
		)
		if buffered > cfg.chunkSize {
			plainLen = cfg.chunkSize
			flag = streamFlagNonFinal
		} else {
			plainLen = buffered
			flag = streamFlagFinal
			if !eof {
				// Defensive invariant: loop only exits with buffered <= chunkSize on EOF.
				return totalWritten, fmt.Errorf("unexpected short read before eof: %w", ErrInvalidStream)
			}
		}

		if _, randErr := rand.Read(nonceBuf); randErr != nil {
			return totalWritten, fmt.Errorf("generate stream chunk nonce: %w", randErr)
		}

		plainLenU32 := uint32(plainLen)
		binary.BigEndian.PutUint64(chunkAAD[StreamHeaderSize:StreamHeaderSize+8], chunkIndex)
		chunkAAD[StreamHeaderSize+8] = flag
		binary.BigEndian.PutUint32(chunkAAD[StreamHeaderSize+9:StreamHeaderSize+13], plainLenU32)

		frameBuf = frameBuf[:0]
		frameBuf = append(frameBuf, flag)
		frameBuf = binary.BigEndian.AppendUint32(frameBuf, plainLenU32)
		frameBuf = append(frameBuf, nonceBuf...)
		frameBuf = aead.Seal(frameBuf, nonceBuf, readBuf[:plainLen], chunkAAD)

		nWritten, writeErr := dst.Write(frameBuf)
		totalWritten += int64(nWritten)
		if writeErr != nil {
			return totalWritten, fmt.Errorf("write ppenc-stream1 chunk %d: %w", chunkIndex, writeErr)
		}

		if flag == streamFlagFinal {
			return totalWritten, nil
		}

		// Shift the single lookahead byte to the start of readBuf for the next chunk.
		readBuf[0] = readBuf[cfg.chunkSize]
		buffered = 1
		if chunkIndex == math.MaxUint64 {
			return totalWritten, fmt.Errorf("stream chunk counter overflow: %w", ErrInvalidStream)
		}
		chunkIndex++
	}
}

// OpenStream verifies and decrypts a ppenc-stream1 ciphertext from src into dst
// using dek and aad (ADR-0024 §5.2).
//
// Any chunk tampering, reordering, duplication, cross-stream splicing,
// truncation prior to the authenticated final chunk, or trailing bytes after
// the final chunk returns [ErrCiphertextTampered]. Because plaintext chunks are
// streamed to dst as each chunk authenticates, callers writing to durable files
// should write to a temporary file and discard it if OpenStream returns an
// error.
func OpenStream(ctx context.Context, dst io.Writer, src io.Reader, dek, aad []byte) (int64, error) {
	if dst == nil || src == nil {
		return 0, fmt.Errorf("stream reader and writer must not be nil: %w", ErrInvalidStream)
	}
	if len(dek) != DEKSize {
		return 0, fmt.Errorf("stream dek length %d must equal %d: %w", len(dek), DEKSize, ErrInvalidKey)
	}

	var hdrBytes [StreamHeaderSize]byte
	if _, err := io.ReadFull(src, hdrBytes[:]); err != nil {
		return 0, fmt.Errorf("read ppenc-stream1 header: %w", ErrInvalidStream)
	}
	hdr, err := InspectStreamHeader(hdrBytes[:])
	if err != nil {
		return 0, err
	}

	streamKey, err := hkdf.Key(sha512.New384, dek, hdr.Salt[:], streamHKDFInfo, DEKSize)
	if err != nil {
		return 0, fmt.Errorf("derive stream subkey: %w", err)
	}
	defer ZeroBytes(streamKey)

	aead, err := newAEAD(hdr.Algorithm, streamKey)
	if err != nil {
		return 0, err
	}

	nonceSize := aead.NonceSize()
	var frameHdr [streamChunkFrameHdr]byte
	nonceBuf := make([]byte, nonceSize)
	ctBuf := make([]byte, hdr.ChunkSize+AEADTagSize)
	plainBuf := make([]byte, 0, hdr.ChunkSize)
	chunkAAD := make([]byte, streamChunkAADPrefix+len(aad))
	copy(chunkAAD[:StreamHeaderSize], hdrBytes[:])
	copy(chunkAAD[streamChunkAADPrefix:], aad)

	var (
		totalPlain int64
		chunkIndex uint64
	)

	for {
		if ctx != nil {
			if ctxErr := ctx.Err(); ctxErr != nil {
				return totalPlain, fmt.Errorf("open stream canceled: %w", ctxErr)
			}
		}

		if _, readErr := io.ReadFull(src, frameHdr[:]); readErr != nil {
			// EOF or short header before the authenticated final chunk indicates
			// stream truncation.
			return totalPlain, fmt.Errorf("truncated ppenc-stream1 before final chunk %d: %w", chunkIndex, ErrCiphertextTampered)
		}

		flag := frameHdr[0]
		if flag != streamFlagNonFinal && flag != streamFlagFinal {
			return totalPlain, fmt.Errorf("invalid chunk flag 0x%02x at chunk %d: %w", flag, chunkIndex, ErrCiphertextTampered)
		}

		plainLenU32 := binary.BigEndian.Uint32(frameHdr[1:5])
		if int(plainLenU32) > hdr.ChunkSize {
			return totalPlain, fmt.Errorf("chunk %d length %d exceeds header chunk size %d: %w", chunkIndex, plainLenU32, hdr.ChunkSize, ErrInvalidStream)
		}
		if plainLenU32 == 0 && (chunkIndex != 0 || flag != streamFlagFinal) {
			return totalPlain, fmt.Errorf("unexpected empty chunk at index %d: %w", chunkIndex, ErrCiphertextTampered)
		}

		if _, readErr := io.ReadFull(src, nonceBuf); readErr != nil {
			return totalPlain, fmt.Errorf("truncated chunk %d nonce: %w", chunkIndex, ErrCiphertextTampered)
		}

		ctLen := int(plainLenU32) + AEADTagSize
		if _, readErr := io.ReadFull(src, ctBuf[:ctLen]); readErr != nil {
			return totalPlain, fmt.Errorf("truncated chunk %d payload: %w", chunkIndex, ErrCiphertextTampered)
		}

		binary.BigEndian.PutUint64(chunkAAD[StreamHeaderSize:StreamHeaderSize+8], chunkIndex)
		chunkAAD[StreamHeaderSize+8] = flag
		binary.BigEndian.PutUint32(chunkAAD[StreamHeaderSize+9:StreamHeaderSize+13], plainLenU32)

		var openErr error
		plainBuf, openErr = aead.Open(plainBuf[:0], nonceBuf, ctBuf[:ctLen], chunkAAD)
		if openErr != nil {
			return totalPlain, fmt.Errorf("authenticate ppenc-stream1 chunk %d: %w", chunkIndex, ErrCiphertextTampered)
		}

		if len(plainBuf) > 0 {
			nWritten, writeErr := dst.Write(plainBuf)
			totalPlain += int64(nWritten)
			if writeErr != nil {
				return totalPlain, fmt.Errorf("write decrypted chunk %d: %w", chunkIndex, writeErr)
			}
		}

		if flag == streamFlagFinal {
			var trailing [1]byte
			nExtra, extraErr := src.Read(trailing[:])
			if nExtra > 0 {
				return totalPlain, fmt.Errorf("unexpected trailing bytes after final chunk: %w", ErrCiphertextTampered)
			}
			if extraErr != nil && !errors.Is(extraErr, io.EOF) {
				return totalPlain, fmt.Errorf("verify stream eof: %w", extraErr)
			}
			return totalPlain, nil
		}

		if chunkIndex == math.MaxUint64 {
			return totalPlain, fmt.Errorf("stream chunk counter overflow: %w", ErrInvalidStream)
		}
		chunkIndex++
	}
}

// SealStreamBytes seals an in-memory plaintext byte slice into a ppenc-stream1
// byte slice using [SealStream].
func SealStreamBytes(ctx context.Context, dek, aad, plaintext []byte, opts ...StreamOption) ([]byte, error) {
	var out bytes.Buffer
	if _, err := SealStream(ctx, &out, bytes.NewReader(plaintext), dek, aad, opts...); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// OpenStreamBytes authenticates and decrypts an in-memory ppenc-stream1 byte
// slice using [OpenStream]. On any tamper, truncation, or trailing-byte error,
// OpenStreamBytes returns nil plaintext alongside the error.
func OpenStreamBytes(ctx context.Context, dek, aad, ciphertext []byte) ([]byte, error) {
	var out bytes.Buffer
	if _, err := OpenStream(ctx, &out, bytes.NewReader(ciphertext), dek, aad); err != nil {
		return nil, err
	}
	res := out.Bytes()
	if res == nil {
		res = []byte{}
	}
	return res, nil
}
