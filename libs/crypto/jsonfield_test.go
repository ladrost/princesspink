// SPDX-License-Identifier: BSD-3-Clause

package crypto_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/ladrost/princesspink/libs/crypto"
)

func TestNormalizeJSONPointer(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		in      string
		want    string
		wantErr error
	}{
		{name: "rfc6901-top", in: "/gm_private_notes", want: "/gm_private_notes"},
		{name: "rfc6901-nested", in: "/contact/email", want: "/contact/email"},
		{name: "rfc6901-escaped", in: "/a~1b/c~0d", want: "/a~1b/c~0d"},
		{name: "jsonpath-top", in: "$.gm_private_notes", want: "/gm_private_notes"},
		{name: "jsonpath-nested", in: "$.contact.email", want: "/contact/email"},
		{name: "empty", in: "", wantErr: crypto.ErrInvalidJSONPath},
		{name: "bare-dollar", in: "$", wantErr: crypto.ErrInvalidJSONPath},
		{name: "dollar-dot", in: "$.", wantErr: crypto.ErrInvalidJSONPath},
		{name: "dollar-empty-seg", in: "$..notes", wantErr: crypto.ErrInvalidJSONPath},
		{name: "bare-slash", in: "/", wantErr: crypto.ErrInvalidJSONPath},
		{name: "double-slash", in: "//notes", wantErr: crypto.ErrInvalidJSONPath},
		{name: "no-prefix", in: "gm_private_notes", wantErr: crypto.ErrInvalidJSONPath},
		{name: "bad-tilde", in: "/bad~2escape", wantErr: crypto.ErrInvalidJSONPath},
		{name: "truncated-tilde", in: "/bad~", wantErr: crypto.ErrInvalidJSONPath},
		{name: "pipe-injection", in: "/notes|extra", wantErr: crypto.ErrInvalidJSONPath},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := crypto.NormalizeJSONPointer(tc.in)
			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("NormalizeJSONPointer(%q): got err=%v, want %v", tc.in, err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("NormalizeJSONPointer(%q): unexpected err=%v", tc.in, err)
			}
			if got != tc.want {
				t.Fatalf("NormalizeJSONPointer(%q): got %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestSealAndOpenJSONFieldSwapRejection(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	ring, err := crypto.NewKeyRing(crypto.KeyEntry{
		Version:   1,
		Algorithm: crypto.AlgAES256GCM,
		Status:    crypto.KeyStatusActive,
		DEK:       mustGenerateDEK(t),
	})
	if err != nil {
		t.Fatalf("NewKeyRing: %v", err)
	}

	baseAAD := crypto.ColumnAAD("user_admin", "groups", "simulation_config", "0193a8b2-c4d5-7e6f-8a9b-0c1d2e3f4a5b")

	// Seal via JSONPath syntax and open via RFC 6901 pointer syntax (canonical equivalence).
	sealedNote, err := crypto.SealJSONField(ctx, ring, baseAAD, "$.gm_private_notes", "Secret campaign plot")
	if err != nil {
		t.Fatalf("SealJSONField: %v", err)
	}
	if !crypto.IsSealedJSONField(sealedNote) {
		t.Fatalf("expected IsSealedJSONField=true for %s", string(sealedNote))
	}
	if strings.Contains(string(sealedNote), "Secret campaign plot") {
		t.Fatalf("plaintext leaked in sealed JSON field: %s", string(sealedNote))
	}

	var decoded string
	if err = crypto.OpenJSONField(ctx, ring, baseAAD, "/gm_private_notes", sealedNote, &decoded); err != nil {
		t.Fatalf("OpenJSONField: %v", err)
	}
	if decoded != "Secret campaign plot" {
		t.Fatalf("decoded mismatch: got %q", decoded)
	}

	// Transplanting sealedNote to a different JSON pointer on the same row fails!
	if err = crypto.OpenJSONField(ctx, ring, baseAAD, "/contact_email", sealedNote, &decoded); !errors.Is(err, crypto.ErrCiphertextTampered) {
		t.Fatalf("pointer swap: got %v, want ErrCiphertextTampered", err)
	}

	// Transplanting sealedNote to a different row primary key fails!
	otherRowAAD := crypto.ColumnAAD("user_admin", "groups", "simulation_config", "0193a8b2-c4d5-7e6f-8a9b-0c1d2e3f4a5c")
	if err = crypto.OpenJSONField(ctx, ring, otherRowAAD, "/gm_private_notes", sealedNote, &decoded); !errors.Is(err, crypto.ErrCiphertextTampered) {
		t.Fatalf("row swap: got %v, want ErrCiphertextTampered", err)
	}

	// Malformed envelopes fail with ErrInvalidEnvelope.
	badWrappers := []json.RawMessage{
		json.RawMessage(`{}`),
		json.RawMessage(`{"_ppenc":123}`),
		json.RawMessage(`{"_ppenc":"abc","extra":"nope"}`),
		json.RawMessage(`{"_ppenc":"!!!not-base64url!!!"}`),
		json.RawMessage(`"plain-string"`),
	}
	for _, bw := range badWrappers {
		if err = crypto.OpenJSONField(ctx, ring, baseAAD, "/gm_private_notes", bw, nil); !errors.Is(err, crypto.ErrInvalidEnvelope) {
			t.Errorf("bad wrapper %s: got %v, want ErrInvalidEnvelope", string(bw), err)
		}
	}
}

func TestSealAndOpenJSONDocumentPreservesStructuralKeys(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	ring, err := crypto.NewKeyRing(crypto.KeyEntry{
		Version:   1,
		Algorithm: crypto.AlgXChaCha20Poly1305,
		Status:    crypto.KeyStatusActive,
		DEK:       mustGenerateDEK(t),
	})
	if err != nil {
		t.Fatalf("NewKeyRing: %v", err)
	}

	baseAAD := crypto.ColumnAAD("user_admin", "groups", "simulation_config", "0193a8b2-c4d5-7e6f-8a9b-0c1d2e3f4a5b")
	origDoc := []byte(`{
		"tick_rate_hours_per_sim_year": 24,
		"prenatal_loss_enabled": true,
		"community_visibility": false,
		"gm_private_notes": "Keep founder lineage mystery hidden",
		"contact": {
			"email": "gm@example.org",
			"locale": "en"
		}
	}`)

	sealedDoc, err := crypto.SealJSONDocument(ctx, ring, baseAAD, origDoc, "/gm_private_notes", "/contact/email")
	if err != nil {
		t.Fatalf("SealJSONDocument: %v", err)
	}

	// Verify structural keys remain readable plaintext while sensitive fields are wrapped.
	var parsed map[string]any
	if err = json.Unmarshal(sealedDoc, &parsed); err != nil {
		t.Fatalf("unmarshal sealed doc: %v", err)
	}
	if parsed["prenatal_loss_enabled"] != true || parsed["community_visibility"] != false {
		t.Fatalf("structural keys altered: %v", parsed)
	}
	if strings.Contains(string(sealedDoc), "Keep founder lineage") || strings.Contains(string(sealedDoc), "gm@example.org") {
		t.Fatalf("sensitive plaintext leaked in sealed JSONB document: %s", string(sealedDoc))
	}

	// Decrypt back and confirm exact values.
	openedDoc, err := crypto.OpenJSONDocument(ctx, ring, baseAAD, sealedDoc, "/gm_private_notes", "/contact/email")
	if err != nil {
		t.Fatalf("OpenJSONDocument: %v", err)
	}
	var opened map[string]any
	if err = json.Unmarshal(openedDoc, &opened); err != nil {
		t.Fatalf("unmarshal opened doc: %v", err)
	}
	if opened["gm_private_notes"] != "Keep founder lineage mystery hidden" {
		t.Fatalf("gm_private_notes mismatch: %v", opened["gm_private_notes"])
	}
	contact, ok := opened["contact"].(map[string]any)
	if !ok || contact["email"] != "gm@example.org" || contact["locale"] != "en" {
		t.Fatalf("contact mismatch: %v", opened["contact"])
	}

	// Swapping the two sealed _ppenc objects inside the same JSONB document fails!
	sealedContact, ok := parsed["contact"].(map[string]any)
	if !ok {
		t.Fatalf("expected contact object")
	}
	parsed["gm_private_notes"], sealedContact["email"] = sealedContact["email"], parsed["gm_private_notes"]
	swappedDoc, err := json.Marshal(parsed)
	if err != nil {
		t.Fatalf("marshal swapped doc: %v", err)
	}
	if _, err = crypto.OpenJSONDocument(ctx, ring, baseAAD, swappedDoc, "/gm_private_notes", "/contact/email"); !errors.Is(err, crypto.ErrCiphertextTampered) {
		t.Fatalf("swapped JSONB fields: got %v, want ErrCiphertextTampered", err)
	}

	// Missing pointer returns ErrInvalidJSONPath.
	if _, err = crypto.SealJSONDocument(ctx, ring, baseAAD, origDoc, "/does_not_exist"); !errors.Is(err, crypto.ErrInvalidJSONPath) {
		t.Fatalf("missing path: got %v, want ErrInvalidJSONPath", err)
	}
}
