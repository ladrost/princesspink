// SPDX-License-Identifier: BSD-3-Clause

package crypto

import (
	"crypto/ecdh"
	"crypto/hpke"
	"crypto/mlkem"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"log/slog"
	"math"
	"strings"
)

const (
	// WrapAlgHPKEMLKEM1024P384AES256GCM is the canonical schema identifier
	// recorded in <schema>.encryption_keys.wrap_alg when DEKs are wrapped with
	// Go 1.27 hybrid post-quantum HPKE (ADR-0024 §1 & §3.1).
	WrapAlgHPKEMLKEM1024P384AES256GCM = "HPKE_MLKEM1024_P384_AES256GCM"

	// MinKEKSeedSize is the minimum input keying material length (32 bytes /
	// 256 bits) accepted by [DeriveKEKPair] and [DeriveKEKFromHex].
	MinKEKSeedSize = 32

	// MinWrappedKeySize is the minimum symmetric key size accepted by [WrapKey].
	MinWrappedKeySize = DEKSize

	// MaxWrappedKeySize is the maximum symmetric key size accepted by [WrapKey]
	// (covering 32-byte DEKs, 48-byte blind-index master keys, and 64-byte
	// composite secrets).
	MaxWrappedKeySize = 64

	kekWrapVersion    uint8 = 0x01
	kekWrapAlgHybrid  uint8 = 0x01
	kekWrapHeaderSize       = 8 // "PPKW" (4B) + ver (1B) + alg (1B) + encLen (2B)
)

var (
	kekWrapMagic = [4]byte{'P', 'P', 'K', 'W'}
	hpkeWrapInfo = []byte("princesspink:v1:kek-wrap:hpke-mlkem1024-p384")
)

// KEKPrivateKey holds a post-quantum hybrid HPKE private Key Encryption Key
// using FIPS 203 ML-KEM-1024 combined with classical P-384 (hpke.MLKEM1024P384)
// for unwrapping schema DEKs and SQLite artifact DEKs (ADR-0024 §1 & §3.1).
//
// Formatting or logging a KEKPrivateKey unconditionally redacts key bytes.
type KEKPrivateKey struct {
	key hpke.PrivateKey
}

// KEKPublicKey holds the public counterpart of a [KEKPrivateKey] for wrapping
// schema DEKs and SQLite artifact DEKs via hpke.MLKEM1024P384 + HKDF-SHA-384 +
// AES-256-GCM.
type KEKPublicKey struct {
	key hpke.PublicKey
}

// GenerateKEKPair generates a fresh random post-quantum hybrid KEK pair using
// Go 1.27 stdlib hpke.MLKEM1024P384().
func GenerateKEKPair() (*KEKPrivateKey, error) {
	priv, err := hpke.MLKEM1024P384().GenerateKey()
	if err != nil {
		return nil, fmt.Errorf("generate hpke mlkem1024-p384 kek pair: %w", err)
	}
	return &KEKPrivateKey{key: priv}, nil
}

// DeriveKEKPair deterministically derives a post-quantum hybrid
// hpke.MLKEM1024P384() KEK pair from ikm using RFC 9180 DeriveKeyPair.
//
// The ikm must contain at least [MinKEKSeedSize] (32) bytes of high-entropy
// keying material (for example the 64-byte local synthetic KEK files generated
// under .local/secrets/kek-*).
func DeriveKEKPair(ikm []byte) (*KEKPrivateKey, error) {
	if len(ikm) < MinKEKSeedSize {
		return nil, fmt.Errorf("kek seed length %d below minimum %d: %w", len(ikm), MinKEKSeedSize, ErrInvalidKey)
	}
	priv, err := hpke.MLKEM1024P384().DeriveKeyPair(ikm)
	if err != nil {
		return nil, fmt.Errorf("derive hpke mlkem1024-p384 kek pair: %w", err)
	}
	return &KEKPrivateKey{key: priv}, nil
}

// DeriveKEKFromHex decodes a hex-encoded KEK seed string (trimming surrounding
// whitespace, matching deploy/local/init-secrets.sh 64-byte hex KEK files) and
// derives the corresponding [KEKPrivateKey].
func DeriveKEKFromHex(hexSeed string) (*KEKPrivateKey, error) {
	cleaned := strings.TrimSpace(hexSeed)
	if cleaned == "" {
		return nil, fmt.Errorf("hex kek seed must not be empty: %w", ErrInvalidKey)
	}
	raw, err := hex.DecodeString(cleaned)
	if err != nil {
		return nil, fmt.Errorf("decode hex kek seed: %w", ErrInvalidKey)
	}
	defer ZeroBytes(raw)
	return DeriveKEKPair(raw)
}

// NewKEKPrivateKeyFromComponents assembles a hybrid [KEKPrivateKey] directly
// from an explicit FIPS 203 [mlkem.DecapsulationKey1024] and a NIST P-384
// [ecdh.PrivateKey].
func NewKEKPrivateKeyFromComponents(pqKey *mlkem.DecapsulationKey1024, classicalKey *ecdh.PrivateKey) (*KEKPrivateKey, error) {
	if pqKey == nil {
		return nil, fmt.Errorf("mlkem-1024 decapsulation key is nil: %w", ErrInvalidKey)
	}
	if classicalKey == nil || classicalKey.Curve() != ecdh.P384() {
		return nil, fmt.Errorf("classical key must be non-nil P-384 ecdh private key: %w", ErrInvalidKey)
	}
	priv, err := hpke.NewHybridPrivateKey(pqKey, classicalKey)
	if err != nil {
		return nil, fmt.Errorf("assemble hybrid hpke private key: %w", ErrInvalidKey)
	}
	if priv.KEM().ID() != hpke.MLKEM1024P384().ID() {
		return nil, fmt.Errorf("unexpected hybrid kem id 0x%04x: %w", priv.KEM().ID(), ErrInvalidAlgorithm)
	}
	return &KEKPrivateKey{key: priv}, nil
}

// NewKEKPublicKeyFromComponents assembles a hybrid [KEKPublicKey] directly
// from an explicit FIPS 203 [mlkem.EncapsulationKey1024] and a NIST P-384
// [ecdh.PublicKey].
func NewKEKPublicKeyFromComponents(pqPub *mlkem.EncapsulationKey1024, classicalPub *ecdh.PublicKey) (*KEKPublicKey, error) {
	if pqPub == nil {
		return nil, fmt.Errorf("mlkem-1024 encapsulation key is nil: %w", ErrInvalidKey)
	}
	if classicalPub == nil || classicalPub.Curve() != ecdh.P384() {
		return nil, fmt.Errorf("classical key must be non-nil P-384 ecdh public key: %w", ErrInvalidKey)
	}
	pub, err := hpke.NewHybridPublicKey(pqPub, classicalPub)
	if err != nil {
		return nil, fmt.Errorf("assemble hybrid hpke public key: %w", ErrInvalidKey)
	}
	if pub.KEM().ID() != hpke.MLKEM1024P384().ID() {
		return nil, fmt.Errorf("unexpected hybrid kem id 0x%04x: %w", pub.KEM().ID(), ErrInvalidAlgorithm)
	}
	return &KEKPublicKey{key: pub}, nil
}

// ParseKEKPrivateKey deserializes a [KEKPrivateKey] from RFC 9180
// SerializePrivateKey bytes produced by [KEKPrivateKey.Bytes].
func ParseKEKPrivateKey(encoded []byte) (*KEKPrivateKey, error) {
	if len(encoded) == 0 {
		return nil, fmt.Errorf("empty kek private key: %w", ErrInvalidKey)
	}
	priv, err := hpke.MLKEM1024P384().NewPrivateKey(encoded)
	if err != nil {
		return nil, fmt.Errorf("parse hpke mlkem1024-p384 private key: %w", ErrInvalidKey)
	}
	return &KEKPrivateKey{key: priv}, nil
}

// ParseKEKPublicKey deserializes a [KEKPublicKey] from RFC 9180
// SerializePublicKey bytes produced by [KEKPublicKey.Bytes].
func ParseKEKPublicKey(encoded []byte) (*KEKPublicKey, error) {
	if len(encoded) == 0 {
		return nil, fmt.Errorf("empty kek public key: %w", ErrInvalidKey)
	}
	pub, err := hpke.MLKEM1024P384().NewPublicKey(encoded)
	if err != nil {
		return nil, fmt.Errorf("parse hpke mlkem1024-p384 public key: %w", ErrInvalidKey)
	}
	return &KEKPublicKey{key: pub}, nil
}

// PublicKey returns the [KEKPublicKey] corresponding to k.
func (k *KEKPrivateKey) PublicKey() *KEKPublicKey {
	if k == nil || k.key == nil {
		return nil
	}
	return &KEKPublicKey{key: k.key.PublicKey()}
}

// Bytes returns the RFC 9180 serialized private key bytes. Handle the returned
// bytes as secret material and wipe them with [ZeroBytes] after use.
func (k *KEKPrivateKey) Bytes() ([]byte, error) {
	if k == nil || k.key == nil {
		return nil, fmt.Errorf("kek private key is nil: %w", ErrInvalidKey)
	}
	raw, err := k.key.Bytes()
	if err != nil {
		return nil, fmt.Errorf("serialize kek private key: %w", err)
	}
	return raw, nil
}

// String implements [fmt.Stringer] and unconditionally redacts private bytes.
func (k *KEKPrivateKey) String() string {
	return "KEKPrivateKey{alg=HPKE_MLKEM1024_P384_AES256GCM key=[REDACTED]}"
}

// GoString implements [fmt.GoStringer] and unconditionally redacts private
// bytes.
func (k *KEKPrivateKey) GoString() string {
	return k.String()
}

// LogValue implements [slog.LogValuer] and emits only non-secret algorithm
// metadata.
func (k *KEKPrivateKey) LogValue() slog.Value {
	return slog.GroupValue(
		slog.String("algorithm", WrapAlgHPKEMLKEM1024P384AES256GCM),
		slog.String("key", "[REDACTED]"),
	)
}

// Bytes returns the RFC 9180 serialized public key bytes.
func (p *KEKPublicKey) Bytes() []byte {
	if p == nil || p.key == nil {
		return nil
	}
	return p.key.Bytes()
}

// WrapDEK wraps a 256-bit ([DEKSize] = 32 bytes) Data Encryption Key under pub
// using post-quantum hybrid HPKE (hpke.MLKEM1024P384 + hpke.HKDFSHA384 +
// hpke.AES256GCM), binding contextInfo (such as schema/key_version or SQLite
// artifact identity) as HPKE authenticated associated data (ADR-0024 §3.1 &
// §5.1).
func WrapDEK(pub *KEKPublicKey, dek, contextInfo []byte) ([]byte, error) {
	if len(dek) != DEKSize {
		return nil, fmt.Errorf("dek length %d must equal %d: %w", len(dek), DEKSize, ErrInvalidKey)
	}
	return WrapKey(pub, dek, contextInfo)
}

// UnwrapDEK unwraps a 256-bit ([DEKSize] = 32 bytes) Data Encryption Key sealed
// by [WrapDEK], verifying contextInfo AAD and returning [ErrCiphertextTampered]
// on authentication failure or key mismatch.
func UnwrapDEK(priv *KEKPrivateKey, wrapped, contextInfo []byte) ([]byte, error) {
	plain, err := UnwrapKey(priv, wrapped, contextInfo)
	if err != nil {
		return nil, err
	}
	if len(plain) != DEKSize {
		ZeroBytes(plain)
		return nil, fmt.Errorf("unwrapped dek length %d does not equal %d: %w", len(plain), DEKSize, ErrInvalidEnvelope)
	}
	return plain, nil
}

// WrapKey wraps symmetric key material of length [MinWrappedKeySize,
// MaxWrappedKeySize] (32–64 bytes, covering both 32-byte DEKs and 48-byte
// blind-index master keys) under pub using hpke.MLKEM1024P384 +
// hpke.HKDFSHA384 + hpke.AES256GCM.
func WrapKey(pub *KEKPublicKey, keyMaterial, contextInfo []byte) ([]byte, error) {
	if pub == nil || pub.key == nil {
		return nil, fmt.Errorf("kek public key is nil: %w", ErrInvalidKey)
	}
	if len(keyMaterial) < MinWrappedKeySize || len(keyMaterial) > MaxWrappedKeySize {
		return nil, fmt.Errorf("key material length %d out of range [%d,%d]: %w", len(keyMaterial), MinWrappedKeySize, MaxWrappedKeySize, ErrInvalidKey)
	}

	enc, sender, err := hpke.NewSender(pub.key, hpke.HKDFSHA384(), hpke.AES256GCM(), hpkeWrapInfo)
	if err != nil {
		return nil, fmt.Errorf("init hpke sender: %w", err)
	}
	encLen := len(enc)
	if encLen == 0 || encLen > math.MaxUint16 {
		return nil, fmt.Errorf("unexpected hpke encapsulated key length %d: %w", encLen, ErrInvalidEnvelope)
	}

	var hdr [kekWrapHeaderSize]byte
	copy(hdr[:4], kekWrapMagic[:])
	hdr[4] = kekWrapVersion
	hdr[5] = kekWrapAlgHybrid
	hdr[6] = byte((encLen >> 8) & 0xff)
	hdr[7] = byte(encLen & 0xff)

	fullAAD := make([]byte, kekWrapHeaderSize+len(contextInfo))
	copy(fullAAD[:kekWrapHeaderSize], hdr[:])
	copy(fullAAD[kekWrapHeaderSize:], contextInfo)

	ct, err := sender.Seal(fullAAD, keyMaterial)
	if err != nil {
		return nil, fmt.Errorf("hpke seal key material: %w", err)
	}

	out := make([]byte, 0, kekWrapHeaderSize+len(enc)+len(ct))
	out = append(out, hdr[:]...)
	out = append(out, enc...)
	out = append(out, ct...)
	return out, nil
}

// UnwrapKey unwraps symmetric key material sealed by [WrapKey] or [WrapDEK]
// under priv, verifying the wire header and contextInfo AAD.
func UnwrapKey(priv *KEKPrivateKey, wrapped, contextInfo []byte) ([]byte, error) {
	if priv == nil || priv.key == nil {
		return nil, fmt.Errorf("kek private key is nil: %w", ErrInvalidKey)
	}
	if len(wrapped) < kekWrapHeaderSize {
		return nil, fmt.Errorf("wrapped key length %d shorter than header %d: %w", len(wrapped), kekWrapHeaderSize, ErrInvalidEnvelope)
	}
	if wrapped[0] != kekWrapMagic[0] || wrapped[1] != kekWrapMagic[1] || wrapped[2] != kekWrapMagic[2] || wrapped[3] != kekWrapMagic[3] {
		return nil, fmt.Errorf("invalid wrapped key magic bytes: %w", ErrInvalidEnvelope)
	}
	if wrapped[4] != kekWrapVersion {
		return nil, fmt.Errorf("unsupported wrapped key version %d: %w", wrapped[4], ErrInvalidEnvelope)
	}
	if wrapped[5] != kekWrapAlgHybrid {
		return nil, fmt.Errorf("unsupported wrapped key algorithm 0x%02x: %w", wrapped[5], ErrInvalidAlgorithm)
	}

	encLen := int(binary.BigEndian.Uint16(wrapped[6:8]))
	if encLen == 0 || len(wrapped) <= kekWrapHeaderSize+encLen+AEADTagSize {
		return nil, fmt.Errorf("truncated wrapped key payload: %w", ErrInvalidEnvelope)
	}
	enc := wrapped[kekWrapHeaderSize : kekWrapHeaderSize+encLen]
	ct := wrapped[kekWrapHeaderSize+encLen:]

	recipient, err := hpke.NewRecipient(enc, priv.key, hpke.HKDFSHA384(), hpke.AES256GCM(), hpkeWrapInfo)
	if err != nil {
		return nil, fmt.Errorf("init hpke recipient: %w", ErrCiphertextTampered)
	}

	fullAAD := make([]byte, kekWrapHeaderSize+len(contextInfo))
	copy(fullAAD[:kekWrapHeaderSize], wrapped[:kekWrapHeaderSize])
	copy(fullAAD[kekWrapHeaderSize:], contextInfo)

	plain, err := recipient.Open(fullAAD, ct)
	if err != nil {
		return nil, fmt.Errorf("hpke open wrapped key: %w", ErrCiphertextTampered)
	}
	if len(plain) < MinWrappedKeySize || len(plain) > MaxWrappedKeySize {
		ZeroBytes(plain)
		return nil, fmt.Errorf("unwrapped key length %d out of range [%d,%d]: %w", len(plain), MinWrappedKeySize, MaxWrappedKeySize, ErrInvalidEnvelope)
	}
	return plain, nil
}
