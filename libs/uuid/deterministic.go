// SPDX-License-Identifier: BSD-3-Clause

package uuid

import (
	"crypto/sha256"
	"encoding/binary"
	"sync"

	guuid "github.com/google/uuid"
)

const (
	// Domain separation label for single-shot Deterministic(seed) digests.
	deterministicSingleDomain = "princesspink:libs/uuid:v7:deterministic:single"

	// Domain separation label for monotonic DeterministicGenerator streams.
	deterministicStreamDomain = "princesspink:libs/uuid:v7:deterministic:stream"

	// Anchor epoch (2026-01-01T00:00:00Z in Unix ms) keeping monotonic sequences
	// well within the 48-bit RFC 9562 UUIDv7 timestamp range.
	deterministicEpochMs uint64 = 1767225600000

	// Maximum 48-bit unsigned Unix millisecond value representable by UUIDv7.
	maxTimestampMs uint64 = (1 << 48) - 1

	// Mask extracting the 12-bit sub-millisecond monotonic sequence field.
	seqMask uint64 = 0x0fff
)

// Deterministic derives a reproducible, non-nil RFC 9562 UUIDv7 solely from
// seed using domain-separated SHA-256 hashing (ADR-0007).
//
// Identical seeds always yield byte-identical UUIDv7 values across runs,
// operating systems, and CPU architectures, enabling deterministic unit and
// fixed-seed simulation cohort tests (make test-sim).
//
// Security and production boundary: never use Deterministic for production
// entity creation or cryptographic tokens.
func Deterministic(seed string) UUID {
	digest := hashSeed(deterministicSingleDomain, seed, 0)
	var b [binaryByteLen]byte
	copy(b[:], digest[:binaryByteLen])

	// Stamp RFC 9562 version 7 (0111) and variant (10xx xxxx) bits.
	b[6] = (version7 << 4) | (b[6] & 0x0f)
	b[8] = rfc9562VariantBits | (b[8] & 0x3f)

	return UUID{raw: guuid.UUID(b)}
}

// DeterministicGenerator produces a reproducible, strictly monotonically
// increasing sequence of RFC 9562 UUIDv7 identifiers from a fixed seed for
// deterministic simulation cohort tests (make test-sim, ADR-0007).
//
// DeterministicGenerator is safe for concurrent use by multiple goroutines.
// Never use DeterministicGenerator for production entity creation or
// cryptographic secrets.
type DeterministicGenerator struct {
	mu          sync.Mutex
	seed        string
	counter     uint64
	lastTimeSeq uint64
}

// NewDeterministicGenerator creates a [DeterministicGenerator] anchored to a
// reproducible starting timestamp derived from seed. Two generators created
// with the same seed produce the exact same strictly ascending sequence of
// RFC 9562 UUIDv7 values.
func NewDeterministicGenerator(seed string) *DeterministicGenerator {
	initDigest := hashSeed(deterministicStreamDomain+":init", seed, 0)
	// Derive a bounded 32-bit millisecond offset (~49.7 days) above the 2026
	// anchor epoch so incrementing timeSeq never overflows 48 bits in tests.
	offsetMs := uint64(binary.BigEndian.Uint32(initDigest[0:4]))
	startMs := deterministicEpochMs + offsetMs
	startSeq := uint64(binary.BigEndian.Uint16(initDigest[4:6])) & seqMask

	return &DeterministicGenerator{
		seed:        seed,
		lastTimeSeq: (startMs << 12) | startSeq,
	}
}

// Next returns the next strictly greater deterministic RFC 9562 UUIDv7 in the
// generator's sequence. Every returned UUID satisfies IsV7() == true and sorts
// strictly after all earlier outputs from the same generator.
func (g *DeterministicGenerator) Next() UUID {
	g.mu.Lock()
	g.counter++
	step := g.counter
	g.lastTimeSeq++
	timeSeq := g.lastTimeSeq
	seed := g.seed
	g.mu.Unlock()

	ms := (timeSeq >> 12) & maxTimestampMs
	seq := timeSeq & seqMask

	// Hash (domain, seed, step) via SHA-256 to derive reproducible rand_b bits
	// without touching math/rand global state.
	digest := hashSeed(deterministicStreamDomain, seed, step)

	var b [binaryByteLen]byte
	var msBuf [8]byte
	binary.BigEndian.PutUint64(msBuf[:], ms)
	copy(b[0:6], msBuf[2:8])

	b[6] = (version7 << 4) | byte((seq>>8)&0x0f)
	b[7] = byte(seq & 0xff)

	copy(b[8:], digest[:8])
	b[8] = rfc9562VariantBits | (b[8] & 0x3f)

	return UUID{raw: guuid.UUID(b)}
}

// Length-prefixes domain and seed alongside a big-endian step counter to
// prevent ambiguous concatenation across inputs.
func hashSeed(domain, seed string, step uint64) [sha256.Size]byte {
	buf := make([]byte, 0, len(domain)+len(seed)+24)
	buf = binary.AppendUvarint(buf, uint64(len(domain)))
	buf = append(buf, domain...)
	buf = binary.AppendUvarint(buf, uint64(len(seed)))
	buf = append(buf, seed...)
	buf = binary.BigEndian.AppendUint64(buf, step)
	return sha256.Sum256(buf)
}
