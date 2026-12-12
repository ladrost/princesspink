// SPDX-License-Identifier: BSD-3-Clause

package main

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	sharedcrypto "github.com/ladrost/princesspink/libs/crypto"
)

func TestInitJWTKeyIdempotentAndRestricted(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	keyPath := filepath.Join(dir, "jwt-signing-key")

	var out bytes.Buffer
	if err := run(context.Background(), []string{"init-jwt-key", "--out=" + keyPath}, &out); err != nil {
		t.Fatalf("first init-jwt-key error: %v", err)
	}
	if !strings.Contains(out.String(), "initialized") {
		t.Fatalf("first init-jwt-key output = %q", out.String())
	}

	info, err := os.Stat(keyPath)
	if err != nil {
		t.Fatalf("stat generated key: %v", err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("key permissions = %o, want 0600", info.Mode().Perm())
	}
	firstBytes, err := os.ReadFile(keyPath)
	if err != nil {
		t.Fatalf("read generated key: %v", err)
	}
	if _, parseErr := sharedcrypto.ParseMLDSASignerPEM(firstBytes, "local-mldsa65-v1"); parseErr != nil {
		t.Fatalf("ParseMLDSASignerPEM(generated): %v", parseErr)
	}

	// Second invocation must be idempotent and leave existing key intact.
	out.Reset()
	if run2Err := run(context.Background(), []string{"init-jwt-key", "--out=" + keyPath}, &out); run2Err != nil {
		t.Fatalf("second init-jwt-key error: %v", run2Err)
	}
	if !strings.Contains(out.String(), "existing non-empty key preserved") {
		t.Fatalf("second init-jwt-key output = %q", out.String())
	}
	secondBytes, err := os.ReadFile(keyPath)
	if err != nil {
		t.Fatalf("read preserved key: %v", err)
	}
	if !bytes.Equal(firstBytes, secondBytes) {
		t.Fatal("second init-jwt-key overwrote existing key bytes")
	}
}

func TestVerifyHTTPProbes(t *testing.T) {
	t.Parallel()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/healthz" || r.URL.Path == "/readyz" {
			w.WriteHeader(http.StatusOK)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	addr := strings.TrimPrefix(srv.URL, "http://")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := verifyHTTPProbes(ctx, addr); err != nil {
		t.Fatalf("verifyHTTPProbes(200) error: %v", err)
	}

	failing := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/readyz" {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer failing.Close()
	if err := verifyHTTPProbes(ctx, strings.TrimPrefix(failing.URL, "http://")); err == nil {
		t.Fatal("verifyHTTPProbes(503) unexpectedly succeeded")
	}
}

func TestRunCommandValidation(t *testing.T) {
	t.Parallel()

	for _, args := range [][]string{
		nil,
		{"unknown"},
		{"init-jwt-key"},
		{"init-jwt-key", "--out=a", "extra"},
		{"verify"},
		{"verify", "--pg-password-file=/tmp/a"},
	} {
		var buf bytes.Buffer
		if err := run(context.Background(), args, &buf); err == nil {
			t.Fatalf("run(%v) expected error, got nil", args)
		}
	}
}
