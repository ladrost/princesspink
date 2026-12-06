// SPDX-License-Identifier: BSD-3-Clause

// Package crypto implements PrincessPink's pure-Go quantum-safe encryption,
// key-wrapping, blind-indexing, signing, and authenticated stream primitives
// (ADR-0024, ADR-0011, ADR-0014, ADR-0023).
//
// All cryptographic primitives in this module compile statically with
// CGO_ENABLED=0 on Linux without OpenSSL or CGo bindings, targeting at least
// 128-bit post-quantum security margins (CNSA 2.0 / NIST FIPS 203 & FIPS 204):
//
// # Authenticated Column and Field Encryption (ppenc1)
//
// [KeyRing] manages versioned 256-bit Data Encryption Keys (DEKs) matching each
// schema's <schema>.encryption_keys ring with [KeyStatusActive],
// [KeyStatusDecryptOnly], and [KeyStatusRetired] lifecycles. [KeyRing.Seal] and
// [KeyRing.Open] encode self-describing ppenc1 binary envelopes using
// [AlgAES256GCM] or [AlgXChaCha20Poly1305], purpose-separated HKDF-SHA-384
// subkeys (via crypto/hkdf), per-operation CSPRNG nonces, and mandatory
// canonical [AAD] binding (built with [ColumnAAD], [ScopedColumnAAD],
// [JSONFieldAAD], or [SQLiteCellAAD]). Any attempt to transplant ciphertext
// across rows, columns, tables, or JSON paths fails AEAD verification with
// [ErrCiphertextTampered].
//
// For Tier 3 JSONB columns that retain queryable non-sensitive structural keys,
// [SealJSONField], [OpenJSONField], [SealJSONDocument], and [OpenJSONDocument]
// encrypt individual values into {"_ppenc": "<base64url(ppenc1)>"} sentinel
// objects bound to their canonical RFC 6901 JSON Pointer path.
//
// # Searchable Blind Indexes and Opaque Token Digests
//
// [BlindIndexRing] and [BlindIndex] compute deterministic 48-byte HMAC-SHA-384
// blind indexes over canonically normalized plaintext ([NormalizeEmail],
// [NormalizeText], or [NormalizeNone]) using independent blind-index master
// keys and HKDF-SHA-384 column subkeys, supporting zero-downtime key rotation
// via [BlindIndexRing.ComputeAllActiveAndLegacy].
//
// [GenerateOpaqueToken], [HashOpaqueToken], and [VerifyOpaqueToken] generate
// CSPRNG opaque tokens of at least 256 bits and hash them with SHA-384 for
// session, refresh, verification, reset, and invitation storage.
//
// # Post-Quantum Hybrid KEK Wrapping and FIPS 204 ML-DSA Signing
//
// [WrapDEK] and [UnwrapDEK] wrap 256-bit DEKs (and [WrapKey] / [UnwrapKey] wrap
// 32–64 byte key material such as 48-byte blind-index master keys) using Go
// 1.27's native RFC 9180 post-quantum hybrid HPKE suite
// (hpke.MLKEM1024P384 + hpke.HKDFSHA384 + hpke.AES256GCM), supporting both
// generated/derived keys ([GenerateKEKPair], [DeriveKEKPair],
// [DeriveKEKFromHex]) and explicit [crypto/mlkem] + P-384 key assembly
// ([NewKEKPrivateKeyFromComponents]).
//
// [MLDSASigner], [MLDSAVerifier], and [MLDSAVerifierSet] provide FIPS 204
// [SigAlgMLDSA65] and [SigAlgMLDSA87] signing, PKCS#8/PKIX PEM serialization,
// compact JWS token signing/verification with overlapping key-ID rotation
// ([MLDSASigner.SignJWS], [MLDSAVerifierSet.VerifyJWS]), and read-only
// scientific SQLite dataset manifest verification ([SignManifest],
// [VerifyManifest], [VerifyManifestAndContent]).
//
// # Chunked Authenticated Streams (ppenc-stream1)
//
// [SealStream] and [OpenStream] (and in-memory helpers [SealStreamBytes] and
// [OpenStreamBytes]) seal arbitrarily large Blob artifacts such as per-female
// Egg-Reserve and per-ejaculation SQLite archives into authenticated 64 KiB
// AEAD chunks whose AAD binds the stream header, chunk index, final-chunk flag,
// chunk length, and caller AAD—rejecting chunk reordering, splicing,
// truncation, or trailing bytes with [ErrCiphertextTampered].
//
// For pure-Go page-level and WAL encryption of active SQLite databases on disk,
// see the sibling package github.com/ladrost/princesspink/libs/crypto/sqlitevfs.
//
// See [ADR-0024] and [ADR-0014] for complete architecture and documentation
// standards.
//
// [ADR-0014]: https://github.com/ladrost/princesspink/blob/main/docs/architecture/ADR-0014-compulsory-go-and-open-source-source-code-documentation.md
// [ADR-0024]: https://github.com/ladrost/princesspink/blob/main/docs/architecture/ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md
package crypto
