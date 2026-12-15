// SPDX-License-Identifier: BSD-3-Clause

package crypto

import (
	"bytes"
	"errors"
	"math"
	"testing"
)

func TestEnvelopeAllocationLimits(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name          string
		nonceSize     int
		overhead      int
		wantOverhead  int
		wantMaxPlain  int
		wantErrTarget error
	}{
		{
			name:         "aes-256-gcm",
			nonceSize:    AlgAES256GCM.NonceSize(),
			overhead:     AEADTagSize,
			wantOverhead: EnvelopeHeaderSize + 12 + AEADTagSize,
			wantMaxPlain: math.MaxInt - (EnvelopeHeaderSize + 12 + AEADTagSize),
		},
		{
			name:         "xchacha20-poly1305",
			nonceSize:    AlgXChaCha20Poly1305.NonceSize(),
			overhead:     AEADTagSize,
			wantOverhead: EnvelopeHeaderSize + 24 + AEADTagSize,
			wantMaxPlain: math.MaxInt - (EnvelopeHeaderSize + 24 + AEADTagSize),
		},
		{
			name:         "exact-max-int-boundary",
			nonceSize:    math.MaxInt - EnvelopeHeaderSize - 1,
			overhead:     1,
			wantOverhead: math.MaxInt,
			wantMaxPlain: 0,
		},
		{
			name:          "zero-nonce",
			nonceSize:     0,
			overhead:      AEADTagSize,
			wantErrTarget: ErrInvalidEnvelope,
		},
		{
			name:          "negative-nonce",
			nonceSize:     -1,
			overhead:      AEADTagSize,
			wantErrTarget: ErrInvalidEnvelope,
		},
		{
			name:          "zero-overhead",
			nonceSize:     12,
			overhead:      0,
			wantErrTarget: ErrInvalidEnvelope,
		},
		{
			name:          "negative-overhead",
			nonceSize:     12,
			overhead:      -16,
			wantErrTarget: ErrInvalidEnvelope,
		},
		{
			name:          "nonce-overflows-with-header",
			nonceSize:     math.MaxInt - EnvelopeHeaderSize + 1,
			overhead:      AEADTagSize,
			wantErrTarget: ErrInvalidEnvelope,
		},
		{
			name:          "overhead-overflows-with-header-and-nonce",
			nonceSize:     12,
			overhead:      math.MaxInt - EnvelopeHeaderSize - 12 + 1,
			wantErrTarget: ErrInvalidEnvelope,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			gotOverhead, gotMaxPlain, err := envelopeAllocationLimits(tc.nonceSize, tc.overhead)
			if tc.wantErrTarget != nil {
				if !errors.Is(err, tc.wantErrTarget) {
					t.Fatalf("envelopeAllocationLimits(%d, %d): got err=%v, want %v", tc.nonceSize, tc.overhead, err, tc.wantErrTarget)
				}
				return
			}
			if err != nil {
				t.Fatalf("envelopeAllocationLimits(%d, %d): unexpected err=%v", tc.nonceSize, tc.overhead, err)
			}
			if gotOverhead != tc.wantOverhead {
				t.Fatalf("totalOverhead = %d, want %d", gotOverhead, tc.wantOverhead)
			}
			if gotMaxPlain != tc.wantMaxPlain {
				t.Fatalf("maxPlaintext = %d, want %d", gotMaxPlain, tc.wantMaxPlain)
			}
		})
	}
}

func TestEnvelopeInternalBoundsAndErrors(t *testing.T) {
	t.Parallel()

	subkey := bytes.Repeat([]byte{0x42}, DEKSize)
	canonicalAAD := []byte("user_admin.users.email_enc|0193a8b2-c4d5-7e6f-8a9b-0c1d2e3f4a5b|1")

	if _, err := sealEnvelope(Algorithm(0xff), 1, subkey, canonicalAAD, []byte("hello")); !errors.Is(err, ErrInvalidAlgorithm) {
		t.Fatalf("sealEnvelope invalid alg: got %v, want ErrInvalidAlgorithm", err)
	}
	if _, err := sealEnvelope(AlgAES256GCM, 1, []byte("short"), canonicalAAD, []byte("hello")); !errors.Is(err, ErrInvalidKey) {
		t.Fatalf("sealEnvelope short key: got %v, want ErrInvalidKey", err)
	}

	ct, err := sealEnvelope(AlgAES256GCM, 1, subkey, canonicalAAD, []byte("hello"))
	if err != nil {
		t.Fatalf("sealEnvelope: %v", err)
	}
	hdr, err := InspectEnvelope(ct)
	if err != nil {
		t.Fatalf("InspectEnvelope: %v", err)
	}

	plain, err := openEnvelope(hdr, subkey, canonicalAAD, ct)
	if err != nil || string(plain) != "hello" {
		t.Fatalf("openEnvelope roundtrip: got=%q err=%v", plain, err)
	}

	badNonceHdr := hdr
	badNonceHdr.NonceSize = hdr.NonceSize + 1
	if _, err = openEnvelope(badNonceHdr, subkey, canonicalAAD, ct); !errors.Is(err, ErrInvalidEnvelope) {
		t.Fatalf("openEnvelope nonce mismatch: got %v, want ErrInvalidEnvelope", err)
	}

	if _, err = openEnvelope(hdr, subkey, canonicalAAD, ct[:EnvelopeHeaderSize+hdr.NonceSize]); !errors.Is(err, ErrInvalidEnvelope) {
		t.Fatalf("openEnvelope truncated ciphertext: got %v, want ErrInvalidEnvelope", err)
	}
}
