// SPDX-License-Identifier: BSD-3-Clause

package main

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/ladrost/princesspink/libs/uuid"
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

	if err := run(context.Background(), []string{"bootstrap", "--unexpected"}, &buf); err == nil {
		t.Fatal("expected error when passing unexpected flags to bootstrap")
	}
}

func TestParseAdminRecoverMFAArgs(t *testing.T) {
	t.Parallel()

	validID, err := uuid.NewUserID()
	if err != nil {
		t.Fatalf("NewUserID: %v", err)
	}

	parsed, err := parseAdminRecoverMFAArgs([]string{
		"--admin-uuid=" + validID.String(),
		"--reason=INC-2026-901 two-person hardware key loss",
	})
	if err != nil {
		t.Fatalf("parseAdminRecoverMFAArgs valid error: %v", err)
	}
	if parsed.AdminUserID != validID {
		t.Fatalf("AdminUserID = %s, want %s", parsed.AdminUserID, validID)
	}
	if parsed.Reason != "INC-2026-901 two-person hardware key loss" {
		t.Fatalf("Reason = %q", parsed.Reason)
	}

	for _, tc := range []struct {
		name string
		args []string
	}{
		{name: "missing both flags", args: nil},
		{name: "invalid uuid", args: []string{"--admin-uuid=not-a-uuid", "--reason=INC-100"}},
		{name: "nil uuid", args: []string{"--admin-uuid=00000000-0000-0000-0000-000000000000", "--reason=INC-100"}},
		{name: "missing reason", args: []string{"--admin-uuid=" + validID.String()}},
		{name: "short reason", args: []string{"--admin-uuid=" + validID.String(), "--reason=no"}},
		{name: "unexpected positional arg", args: []string{"--admin-uuid=" + validID.String(), "--reason=INC-100", "extra"}},
	} {
		if _, badErr := parseAdminRecoverMFAArgs(tc.args); badErr == nil {
			t.Fatalf("%s: expected parse error, got nil", tc.name)
		}
	}
}
