// SPDX-License-Identifier: BSD-3-Clause

package crypto_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"io"
	"strconv"
	"testing"

	"github.com/ladrost/princesspink/libs/crypto"
)

type trickleReader struct {
	data []byte
	step int
	pos  int
}

func (r *trickleReader) Read(p []byte) (int, error) {
	if r.pos >= len(r.data) {
		return 0, io.EOF
	}
	n := min(len(p), r.step, len(r.data)-r.pos)
	copy(p[:n], r.data[r.pos:r.pos+n])
	r.pos += n
	return n, nil
}

func TestStreamSealOpenRoundTripAcrossBoundaries(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	dek := mustGenerateDEK(t)
	aad := []byte("egg_reserve|0193a8b2-c4d5-7e6f-8a9b-0c1d2e3f4a5b")

	sizes := []int{0, 1, 1023, 1024, 1025, 65535, 65536, 65537, 200000}
	for _, alg := range []crypto.Algorithm{crypto.AlgAES256GCM, crypto.AlgXChaCha20Poly1305} {
		for _, size := range sizes {
			t.Run(alg.String()+"/bytes-"+strconv.Itoa(size), func(t *testing.T) {
				plain := make([]byte, size)
				if _, err := rand.Read(plain); err != nil {
					t.Fatalf("rand.Read: %v", err)
				}

				var sealed bytes.Buffer
				src := &trickleReader{data: plain, step: 777}
				nSealed, err := crypto.SealStream(ctx, &sealed, src, dek, aad, crypto.WithStreamAlgorithm(alg))
				if err != nil {
					t.Fatalf("SealStream: %v", err)
				}
				if int64(sealed.Len()) != nSealed {
					t.Fatalf("SealStream returned %d, buffer has %d", nSealed, sealed.Len())
				}

				hdr, err := crypto.InspectStreamHeader(sealed.Bytes())
				if err != nil {
					t.Fatalf("InspectStreamHeader: %v", err)
				}
				if hdr.Version != crypto.StreamVersion || hdr.Algorithm != alg || hdr.ChunkSize != crypto.DefaultStreamChunkSize {
					t.Fatalf("unexpected StreamHeader: %+v", hdr)
				}

				opened, err := crypto.OpenStreamBytes(ctx, dek, aad, sealed.Bytes())
				if err != nil {
					t.Fatalf("OpenStreamBytes: %v", err)
				}
				if !bytes.Equal(opened, plain) {
					t.Fatalf("opened mismatch: got %d bytes, want %d bytes", len(opened), len(plain))
				}
			})
		}
	}
}

// parseStreamFrames splits a ppenc-stream1 byte slice into its 32-byte header
// and individual encoded chunk frames for adversarial tamper tests.
func parseStreamFrames(t *testing.T, stream []byte, nonceSize int) (header []byte, frames [][]byte) {
	t.Helper()
	if len(stream) < crypto.StreamHeaderSize {
		t.Fatalf("stream too short")
	}
	header = bytes.Clone(stream[:crypto.StreamHeaderSize])
	pos := crypto.StreamHeaderSize
	for pos < len(stream) {
		if pos+5 > len(stream) {
			t.Fatalf("truncated chunk header at %d", pos)
		}
		plainLen := int(binary.BigEndian.Uint32(stream[pos+1 : pos+5]))
		frameLen := 5 + nonceSize + plainLen + crypto.AEADTagSize
		if pos+frameLen > len(stream) {
			t.Fatalf("truncated chunk frame at %d", pos)
		}
		frames = append(frames, bytes.Clone(stream[pos:pos+frameLen]))
		pos += frameLen
	}
	return header, frames
}

func TestStreamReorderTruncationSpliceAndTamperRejection(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	dek := mustGenerateDEK(t)
	aad := []byte("ejaculation|0193a8b2-c4d5-7e6f-8a9b-0c1d2e3f4a5b")

	// Use 1 KiB chunks to produce 4 distinct chunks cleanly.
	plainA := bytes.Repeat([]byte("A1B2C3D4"), 440) // 3520 bytes -> 4 chunks (1024, 1024, 1024, 448)
	plainB := bytes.Repeat([]byte("Z9Y8X7W6"), 440)

	streamA, err := crypto.SealStreamBytes(ctx, dek, aad, plainA, crypto.WithStreamChunkSize(1024))
	if err != nil {
		t.Fatalf("SealStreamBytes A: %v", err)
	}
	streamB, err := crypto.SealStreamBytes(ctx, dek, aad, plainB, crypto.WithStreamChunkSize(1024))
	if err != nil {
		t.Fatalf("SealStreamBytes B: %v", err)
	}

	hdrA, framesA := parseStreamFrames(t, streamA, crypto.AlgAES256GCM.NonceSize())
	_, framesB := parseStreamFrames(t, streamB, crypto.AlgAES256GCM.NonceSize())
	if len(framesA) != 4 || len(framesB) != 4 {
		t.Fatalf("expected 4 chunks, got A=%d B=%d", len(framesA), len(framesB))
	}

	join := func(hdr []byte, chunks ...[]byte) []byte {
		var buf bytes.Buffer
		buf.Write(hdr)
		for _, ch := range chunks {
			buf.Write(ch)
		}
		return buf.Bytes()
	}

	forgedEarlyFinal := bytes.Clone(framesA[0])
	forgedEarlyFinal[0] = 0x01 // Attempt to turn chunk 0 into final chunk.

	tamperCases := []struct {
		name string
		data []byte
		dek  []byte
		aad  []byte
	}{
		{
			name: "chunk-reorder-0-and-1",
			data: join(hdrA, framesA[1], framesA[0], framesA[2], framesA[3]),
			dek:  dek,
			aad:  aad,
		},
		{
			name: "chunk-duplicate-0",
			data: join(hdrA, framesA[0], framesA[0], framesA[2], framesA[3]),
			dek:  dek,
			aad:  aad,
		},
		{
			name: "chunk-omission-drop-middle",
			data: join(hdrA, framesA[0], framesA[2], framesA[3]),
			dek:  dek,
			aad:  aad,
		},
		{
			name: "truncation-drop-final-chunk",
			data: join(hdrA, framesA[0], framesA[1], framesA[2]),
			dek:  dek,
			aad:  aad,
		},
		{
			name: "truncation-mid-final-chunk",
			data: streamA[:len(streamA)-7],
			dek:  dek,
			aad:  aad,
		},
		{
			name: "forged-final-flag-early-truncation",
			data: join(hdrA, forgedEarlyFinal),
			dek:  dek,
			aad:  aad,
		},
		{
			name: "trailing-garbage-after-final-chunk",
			data: append(bytes.Clone(streamA), 0x00),
			dek:  dek,
			aad:  aad,
		},
		{
			name: "cross-stream-chunk-splice",
			data: join(hdrA, framesA[0], framesB[1], framesA[2], framesA[3]),
			dek:  dek,
			aad:  aad,
		},
		{
			name: "wrong-aad",
			data: streamA,
			dek:  dek,
			aad:  []byte("ejaculation|0193a8b2-c4d5-7e6f-8a9b-0c1d2e3f4a5c"),
		},
		{
			name: "wrong-dek",
			data: streamA,
			dek:  mustGenerateDEK(t),
			aad:  aad,
		},
	}

	for _, tc := range tamperCases {
		t.Run(tc.name, func(t *testing.T) {
			out, openErr := crypto.OpenStreamBytes(ctx, tc.dek, tc.aad, tc.data)
			if !errors.Is(openErr, crypto.ErrCiphertextTampered) {
				t.Fatalf("%s: got err=%v, want ErrCiphertextTampered", tc.name, openErr)
			}
			if out != nil {
				t.Fatalf("%s: expected nil plaintext slice on error", tc.name)
			}
		})
	}

	// Invalid header and options return ErrInvalidStream / ErrInvalidAlgorithm.
	if _, err = crypto.SealStreamBytes(ctx, dek, aad, plainA, crypto.WithStreamChunkSize(128)); !errors.Is(err, crypto.ErrInvalidStream) {
		t.Errorf("too small chunk size: got %v, want ErrInvalidStream", err)
	}
	if _, err = crypto.InspectStreamHeader([]byte("BADMAGIC")); !errors.Is(err, crypto.ErrInvalidStream) {
		t.Errorf("bad header: got %v, want ErrInvalidStream", err)
	}
}
