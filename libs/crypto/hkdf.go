// SPDX-License-Identifier: BSD-3-Clause

package crypto

import (
	"crypto/hkdf"
	"crypto/sha512"
	"encoding/binary"
	"fmt"
)

const (
	// Maximum RFC 5869 output length (255 * HashLen) for HKDF-SHA-384
	// (255 * 48 = 12240 bytes).
	hkdfMaxOutputBytes = 255 * sha512.Size384

	hkdfPrefixEnc  = "princesspink:v1:enc:"
	hkdfPrefixBidx = "princesspink:v1:bidx:"
)

// ZeroBytes overwrites every byte in b with zero to limit the lifetime of
// transient key material in memory.
func ZeroBytes(b []byte) {
	clear(b)
}

// DeriveSubkey derives a purpose-separated subkey of length bytes from
// masterKey using HKDF-SHA-384 (RFC 5869) with the big-endian 16-bit
// keyVersion as salt and info as the domain-separation label (ADR-0024 §3.1).
//
// The masterKey must contain at least [DEKSize] (32) bytes, keyVersion must be
// at least 1, info must be non-empty, and length must be in [1, 12240].
func DeriveSubkey(masterKey []byte, keyVersion uint16, info string, length int) ([]byte, error) {
	if len(masterKey) < DEKSize {
		return nil, fmt.Errorf("master key length %d below minimum %d: %w", len(masterKey), DEKSize, ErrInvalidKey)
	}
	if keyVersion == 0 {
		return nil, fmt.Errorf("key version must be >= 1: %w", ErrInvalidKey)
	}
	if info == "" {
		return nil, fmt.Errorf("hkdf info must not be empty: %w", ErrInvalidAAD)
	}
	if length <= 0 || length > hkdfMaxOutputBytes {
		return nil, fmt.Errorf("hkdf output length %d out of range [1,%d]: %w", length, hkdfMaxOutputBytes, ErrInvalidKey)
	}

	var salt [2]byte
	binary.BigEndian.PutUint16(salt[:], keyVersion)

	subkey, err := hkdf.Key(sha512.New384, masterKey, salt[:], info, length)
	if err != nil {
		return nil, fmt.Errorf("derive hkdf-sha384 subkey: %w", err)
	}
	return subkey, nil
}

// DeriveEncryptionSubkey derives a 32-byte (256-bit) AEAD column or scoped
// subkey from dek using HKDF-SHA-384 and the canonical domain info derived from
// aad (ADR-0024 §3.1).
//
// For whole-column and JSONB field encryption, the HKDF info is
// "princesspink:v1:enc:<schema>:<table>:<column>". When aad carries a SubScope
// (such as a chat channel_id), the HKDF info is
// "princesspink:v1:enc:<schema>:<table>:<column>|<subscope>".
func DeriveEncryptionSubkey(dek []byte, keyVersion uint16, aad AAD) ([]byte, error) {
	if len(dek) != DEKSize {
		return nil, fmt.Errorf("dek length %d must equal %d: %w", len(dek), DEKSize, ErrInvalidKey)
	}
	info, err := aad.HKDFInfo()
	if err != nil {
		return nil, err
	}
	return DeriveSubkey(dek, keyVersion, info, DEKSize)
}

// DeriveBlindIndexSubkey derives a 48-byte (384-bit) column-scoped blind-index
// subkey from blindIndexMasterKey using HKDF-SHA-384 and info
// "princesspink:v1:bidx:<schema>:<table>:<column>" (ADR-0024 §3.1).
//
// The blindIndexMasterKey must contain at least [BlindIndexKeySize] (48) bytes
// and must be cryptographically independent from any AEAD encryption DEK.
func DeriveBlindIndexSubkey(blindIndexMasterKey []byte, keyVersion uint16, scope BlindIndexScope) ([]byte, error) {
	if len(blindIndexMasterKey) < BlindIndexKeySize {
		return nil, fmt.Errorf("blind-index master key length %d below minimum %d: %w", len(blindIndexMasterKey), BlindIndexKeySize, ErrInvalidKey)
	}
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	info := hkdfPrefixBidx + scope.Schema + ":" + scope.Table + ":" + scope.Column
	return DeriveSubkey(blindIndexMasterKey, keyVersion, info, BlindIndexSize)
}
