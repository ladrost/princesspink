// SPDX-License-Identifier: BSD-3-Clause

package crypto

import "errors"

var (
	// ErrCiphertextTampered indicates that AEAD authentication, HPKE unwrap
	// authentication, or ppenc-stream1 integrity checks failed because the
	// ciphertext, header, nonce, tag, chunk ordering, or associated data (AAD)
	// was modified or transplanted across rows, columns, tables, or JSON paths.
	ErrCiphertextTampered = errors.New("crypto: ciphertext authentication failed")

	// ErrInvalidEnvelope indicates that a ppenc1 binary ciphertext envelope,
	// wrapped-DEK envelope, or JSONB {"_ppenc": ...} wrapper is malformed,
	// truncated, or uses an unsupported format version.
	ErrInvalidEnvelope = errors.New("crypto: invalid ciphertext envelope")

	// ErrInvalidStream indicates that a ppenc-stream1 header, chunk framing, or
	// stream option is malformed or exceeds configured bounds.
	ErrInvalidStream = errors.New("crypto: invalid encrypted stream")

	// ErrInvalidKey indicates that key material, a seed, a token length, or a
	// serialized key encoding is nil, empty, has an invalid length, or fails
	// structural validation.
	ErrInvalidKey = errors.New("crypto: invalid key material")

	// ErrInvalidAAD indicates that canonical structured associated data (AAD)
	// contains missing required coordinates or forbidden delimiter/control
	// characters.
	ErrInvalidAAD = errors.New("crypto: invalid associated data")

	// ErrKeyNotFound indicates that the key version encoded in a ciphertext
	// header or requested by the caller does not exist in the key ring.
	ErrKeyNotFound = errors.New("crypto: key version not found")

	// ErrNoActiveKey indicates that no key with [KeyStatusActive] is configured
	// in the key ring for encrypting or computing new blind indexes.
	ErrNoActiveKey = errors.New("crypto: no active key in ring")

	// ErrKeyRetired indicates that a requested key version has status
	// [KeyStatusRetired] and may no longer be used for cryptographic operations.
	ErrKeyRetired = errors.New("crypto: key version is retired")

	// ErrKeyDecryptOnly indicates that a key version has status
	// [KeyStatusDecryptOnly] and may not be used for new writes.
	ErrKeyDecryptOnly = errors.New("crypto: key version is decrypt-only")

	// ErrInvalidKeyRing indicates that a key ring configuration or rotation
	// violates ring invariants (such as duplicate versions, multiple active
	// keys, invalid status transitions, or retiring an active key).
	ErrInvalidKeyRing = errors.New("crypto: invalid key ring")

	// ErrInvalidSignature indicates that a FIPS 204 ML-DSA signature, JWS token,
	// or scientific dataset manifest verification failed.
	ErrInvalidSignature = errors.New("crypto: invalid signature")

	// ErrInvalidJSONPath indicates that a JSON Pointer / JSON path is malformed,
	// targets an unsupported root or non-object path, or cannot be resolved in
	// a JSON document.
	ErrInvalidJSONPath = errors.New("crypto: invalid json path")

	// ErrInvalidAlgorithm indicates that an AEAD, wrap, or signature algorithm
	// identifier is unknown or unsupported.
	ErrInvalidAlgorithm = errors.New("crypto: unsupported algorithm")
)
