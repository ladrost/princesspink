// SPDX-License-Identifier: BSD-3-Clause

package main

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

func TestRunVersionAndUnknownSubcommand(t *testing.T) {
	t.Parallel()

	var buf bytes.Buffer
	if err := run(context.Background(), []string{"version"}, &buf); err != nil {
		t.Fatalf("run(version) unexpected error: %v", err)
	}
	if !strings.Contains(buf.String(), "user-admin version=") {
		t.Fatalf("unexpected version output: %q", buf.String())
	}

	if err := run(context.Background(), []string{"unknown-cmd"}, &buf); err == nil {
		t.Fatal("expected error for unknown subcommand, got nil")
	}
}
