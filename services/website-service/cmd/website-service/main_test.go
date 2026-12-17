// SPDX-License-Identifier: BSD-3-Clause

package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
)

func TestRunVersionAndHealthcheck(t *testing.T) {
	t.Parallel()

	var out bytes.Buffer
	if err := run(t.Context(), []string{"version"}, &out); err != nil {
		t.Fatalf("run(version) error: %v", err)
	}
	if !strings.Contains(out.String(), "website-service version=") {
		t.Fatalf("unexpected version output: %q", out.String())
	}

	if err := run(t.Context(), []string{"unknown-cmd"}, &out); err == nil {
		t.Fatal("expected error on unknown subcommand")
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/readyz" {
			w.WriteHeader(http.StatusOK)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	parsed, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatalf("url.Parse: %v", err)
	}
	port, err := strconv.Atoi(parsed.Port())
	if err != nil {
		t.Fatalf("strconv.Atoi port: %v", err)
	}

	if err := run(t.Context(), []string{"healthcheck", "-port", strconv.Itoa(port)}, &out); err != nil {
		t.Fatalf("run(healthcheck) error: %v", err)
	}
}
