// SPDX-License-Identifier: BSD-3-Clause

package crypto

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/binary"
	"fmt"
	"math"
	"strings"

	"golang.org/x/crypto/chacha20poly1305"
)

const (
	// DEKSize is the required length in bytes (256 bits) of every symmetric
	// Data Encryption Key (DEK) used by ppenc1, ppenc-stream1, and sqlitevfs.
	DEKSize = 32

	// EnvelopeVersion is the current binary format version of ppenc1 envelopes.
	EnvelopeVersion uint8 = 0x01

	// EnvelopeHeaderSize is the fixed byte length of the ppenc1 prefix:
	// magic (2B) + version (1B) + algorithm (1B) + key_version (2B).
	EnvelopeHeaderSize = 6

	// AEADTagSize is the authentication tag size in bytes for both AES-256-GCM
	// and XChaCha20-Poly1305.
	AEADTagSize = 16

	envelopeMagic0 byte = 'P'
	envelopeMagic1 byte = 'P'

	// NIST SP 800-38D maximum plaintext byte count for AES-256-GCM
	// ((2^39 - 256) bits = 64 GiB - 32 bytes).
	maxAESGCMPlaintext int64 = (1 << 36) - 32
)

// Algorithm identifies the symmetric AEAD cipher encoded in ppenc1 and
// ppenc-stream1 headers (ADR-0024 §1 & §3.2).
type Algorithm uint8

const (
	// AlgAES256GCM selects NIST SP 800-38D AES-256-GCM (256-bit key, 96-bit
	// random nonce, 128-bit authentication tag). Default algorithm for hardware
	// AES-NI / ARMv8-CE acceleration.
	AlgAES256GCM Algorithm = 0x01

	// AlgXChaCha20Poly1305 selects XChaCha20-Poly1305 (256-bit key, 192-bit
	// random nonce, 128-bit authentication tag) for high-volume stateless
	// encryption.
	AlgXChaCha20Poly1305 Algorithm = 0x02
)

// Valid reports whether a is a supported PrincessPink AEAD algorithm.
func (a Algorithm) Valid() bool {
	return a == AlgAES256GCM || a == AlgXChaCha20Poly1305
}

// String returns the canonical SQL/schema algorithm identifier matching
// <schema>.encryption_keys.aead_alg ("AES_256_GCM" or "XCHACHA20_POLY1305").
func (a Algorithm) String() string {
	switch a {
	case AlgAES256GCM:
		return "AES_256_GCM"
	case AlgXChaCha20Poly1305:
		return "XCHACHA20_POLY1305"
	default:
		return fmt.Sprintf("UNKNOWN_ALG(0x%02x)", uint8(a))
	}
}

// NonceSize returns the AEAD nonce length in bytes (12 for AES-256-GCM, 24 for
// XChaCha20-Poly1305), or 0 for an unsupported algorithm.
func (a Algorithm) NonceSize() int {
	switch a {
	case AlgAES256GCM:
		return 12
	case AlgXChaCha20Poly1305:
		return chacha20poly1305.NonceSizeX
	default:
		return 0
	}
}

// ParseAlgorithm parses a canonical algorithm name ("AES_256_GCM" or
// "XCHACHA20_POLY1305", case-insensitive, accepting hyphenated aliases such as
// "aes-256-gcm" and "xchacha20-poly1305").
func ParseAlgorithm(raw string) (Algorithm, error) {
	normalized := strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(raw), "-", "_"))
	switch normalized {
	case "AES_256_GCM":
		return AlgAES256GCM, nil
	case "XCHACHA20_POLY1305":
		return AlgXChaCha20Poly1305, nil
	default:
		return 0, fmt.Errorf("unknown aead algorithm %q: %w", raw, ErrInvalidAlgorithm)
	}
}

// EnvelopeHeader contains the unencrypted metadata parsed from a ppenc1 binary
// ciphertext prefix without decrypting the payload.
type EnvelopeHeader struct {
	// Version is the ppenc wire format version (currently [EnvelopeVersion]).
	Version uint8

	// Algorithm is the AEAD cipher used to seal the payload.
	Algorithm Algorithm

	// KeyVersion is the 1-based DEK version from <schema>.encryption_keys.
	KeyVersion uint16

	// NonceSize is the nonce byte length implied by Algorithm.
	NonceSize int
}

// InspectEnvelope parses and validates the leading header of a ppenc1 binary
// ciphertext without decrypting or authenticating the payload.
//
// Callers (such as online key-rotation jobs) can inspect [EnvelopeHeader] to
// identify ciphertexts encrypted under superseded key versions before
// re-encrypting them.
func InspectEnvelope(ciphertext []byte) (EnvelopeHeader, error) {
	if len(ciphertext) < EnvelopeHeaderSize {
		return EnvelopeHeader{}, fmt.Errorf("ciphertext length %d shorter than header %d: %w", len(ciphertext), EnvelopeHeaderSize, ErrInvalidEnvelope)
	}
	if ciphertext[0] != envelopeMagic0 || ciphertext[1] != envelopeMagic1 {
		return EnvelopeHeader{}, fmt.Errorf("invalid ppenc magic bytes: %w", ErrInvalidEnvelope)
	}
	ver := ciphertext[2]
	if ver != EnvelopeVersion {
		return EnvelopeHeader{}, fmt.Errorf("unsupported ppenc version %d: %w", ver, ErrInvalidEnvelope)
	}
	alg := Algorithm(ciphertext[3])
	if !alg.Valid() {
		return EnvelopeHeader{}, fmt.Errorf("unsupported ppenc algorithm 0x%02x: %w", ciphertext[3], ErrInvalidEnvelope)
	}
	keyVersion := binary.BigEndian.Uint16(ciphertext[4:6])
	if keyVersion == 0 {
		return EnvelopeHeader{}, fmt.Errorf("ppenc key version must be >= 1: %w", ErrInvalidEnvelope)
	}

	nonceSize := alg.NonceSize()
	minLen := EnvelopeHeaderSize + nonceSize + AEADTagSize
	if len(ciphertext) < minLen {
		return EnvelopeHeader{}, fmt.Errorf("ciphertext length %d below minimum %d for %s: %w", len(ciphertext), minLen, alg, ErrInvalidEnvelope)
	}

	return EnvelopeHeader{
		Version:    ver,
		Algorithm:  alg,
		KeyVersion: keyVersion,
		NonceSize:  nonceSize,
	}, nil
}

func newAEAD(alg Algorithm, key []byte) (cipher.AEAD, error) {
	if len(key) != DEKSize {
		return nil, fmt.Errorf("aead key length %d must equal %d: %w", len(key), DEKSize, ErrInvalidKey)
	}
	switch alg {
	case AlgAES256GCM:
		block, err := aes.NewCipher(key)
		if err != nil {
			return nil, fmt.Errorf("create aes-256 block cipher: %w", err)
		}
		aead, err := cipher.NewGCM(block)
		if err != nil {
			return nil, fmt.Errorf("create aes-256-gcm: %w", err)
		}
		return aead, nil
	case AlgXChaCha20Poly1305:
		aead, err := chacha20poly1305.NewX(key)
		if err != nil {
			return nil, fmt.Errorf("create xchacha20-poly1305: %w", err)
		}
		return aead, nil
	default:
		return nil, fmt.Errorf("unsupported aead algorithm 0x%02x: %w", uint8(alg), ErrInvalidAlgorithm)
	}
}

// envelopeAllocationLimits validates AEAD framing sizes and returns the fixed
// ppenc1 overhead (header + nonce + tag) along with the maximum plaintext byte
// length whose total envelope size fits in a signed Go int without overflow.
func envelopeAllocationLimits(nonceSize, overhead int) (totalOverhead, maxPlaintext int, err error) {
	if nonceSize <= 0 || overhead <= 0 {
		return 0, 0, fmt.Errorf("invalid aead size parameters (nonce=%d, overhead=%d): %w", nonceSize, overhead, ErrInvalidEnvelope)
	}
	if nonceSize > math.MaxInt-EnvelopeHeaderSize || overhead > math.MaxInt-EnvelopeHeaderSize-nonceSize {
		return 0, 0, fmt.Errorf("aead size parameters overflow int capacity (nonce=%d, overhead=%d): %w", nonceSize, overhead, ErrInvalidEnvelope)
	}
	totalOverhead = EnvelopeHeaderSize + nonceSize + overhead
	return totalOverhead, math.MaxInt - totalOverhead, nil
}

func sealEnvelope(alg Algorithm, keyVersion uint16, subkey, canonicalAAD, plaintext []byte) ([]byte, error) {
	aead, err := newAEAD(alg, subkey)
	if err != nil {
		return nil, err
	}

	nonceSize := aead.NonceSize()
	overhead := aead.Overhead()
	totalOverhead, maxPlaintext, err := envelopeAllocationLimits(nonceSize, overhead)
	if err != nil {
		return nil, err
	}
	// Guard len(plaintext) and len(canonicalAAD) directly before summing slice
	// capacities so signed int arithmetic cannot overflow (CWE-190), and enforce
	// AES-GCM's 64 GiB - 32 B limit before crypto/cipher panics.
	if len(plaintext) > maxPlaintext {
		return nil, fmt.Errorf("plaintext length %d exceeds maximum envelope capacity %d: %w", len(plaintext), maxPlaintext, ErrInvalidEnvelope)
	}
	if alg == AlgAES256GCM && int64(len(plaintext)) > maxAESGCMPlaintext {
		return nil, fmt.Errorf("plaintext length %d exceeds aes-256-gcm limit %d: %w", len(plaintext), maxAESGCMPlaintext, ErrInvalidEnvelope)
	}
	if len(canonicalAAD) > math.MaxInt-EnvelopeHeaderSize {
		return nil, fmt.Errorf("aad length %d exceeds maximum envelope capacity %d: %w", len(canonicalAAD), math.MaxInt-EnvelopeHeaderSize, ErrInvalidEnvelope)
	}

	nonce := make([]byte, nonceSize)
	if _, err = rand.Read(nonce); err != nil {
		return nil, fmt.Errorf("generate aead nonce: %w", err)
	}

	out := make([]byte, EnvelopeHeaderSize, totalOverhead+len(plaintext))
	out[0] = envelopeMagic0
	out[1] = envelopeMagic1
	out[2] = EnvelopeVersion
	out[3] = uint8(alg)
	binary.BigEndian.PutUint16(out[4:6], keyVersion)

	// Authenticate both the 6-byte wire header and the canonical structured AAD
	// so any bit flip in magic, version, alg, or key_version fails GCM/Poly1305.
	fullAAD := make([]byte, EnvelopeHeaderSize+len(canonicalAAD))
	copy(fullAAD[:EnvelopeHeaderSize], out[:EnvelopeHeaderSize])
	copy(fullAAD[EnvelopeHeaderSize:], canonicalAAD)

	out = append(out, nonce...)
	out = aead.Seal(out, nonce, plaintext, fullAAD)
	return out, nil
}

func openEnvelope(hdr EnvelopeHeader, subkey, canonicalAAD, ciphertext []byte) ([]byte, error) {
	aead, err := newAEAD(hdr.Algorithm, subkey)
	if err != nil {
		return nil, err
	}

	if len(canonicalAAD) > math.MaxInt-EnvelopeHeaderSize {
		return nil, fmt.Errorf("aad length %d exceeds maximum envelope capacity %d: %w", len(canonicalAAD), math.MaxInt-EnvelopeHeaderSize, ErrInvalidEnvelope)
	}
	if hdr.NonceSize != aead.NonceSize() {
		return nil, fmt.Errorf("envelope nonce size %d does not match %s (%d): %w", hdr.NonceSize, hdr.Algorithm, aead.NonceSize(), ErrInvalidEnvelope)
	}
	minCiphertextLen, _, err := envelopeAllocationLimits(hdr.NonceSize, aead.Overhead())
	if err != nil {
		return nil, err
	}
	if len(ciphertext) < minCiphertextLen {
		return nil, fmt.Errorf("ciphertext length %d below minimum %d for %s: %w", len(ciphertext), minCiphertextLen, hdr.Algorithm, ErrInvalidEnvelope)
	}

	nonceStart := EnvelopeHeaderSize
	nonceEnd := nonceStart + hdr.NonceSize
	nonce := ciphertext[nonceStart:nonceEnd]
	payload := ciphertext[nonceEnd:]

	fullAAD := make([]byte, EnvelopeHeaderSize+len(canonicalAAD))
	copy(fullAAD[:EnvelopeHeaderSize], ciphertext[:EnvelopeHeaderSize])
	copy(fullAAD[EnvelopeHeaderSize:], canonicalAAD)

	plain, err := aead.Open(nil, nonce, payload, fullAAD)
	if err != nil {
		return nil, fmt.Errorf("open ppenc1 (%s, kv=%d): %w", hdr.Algorithm, hdr.KeyVersion, ErrCiphertextTampered)
	}
	if plain == nil {
		plain = []byte{}
	}
	return plain, nil
}
