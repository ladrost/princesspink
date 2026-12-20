// SPDX-License-Identifier: BSD-3-Clause

package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCLISubcommands(t *testing.T) {
	t.Parallel()

	ctx := context.Background()

	var out bytes.Buffer
	if err := run(ctx, []string{"version"}, &out); err != nil {
		t.Fatalf("run(version) error: %v", err)
	}
	if !strings.Contains(out.String(), "releaseprep") {
		t.Fatalf("unexpected version output: %q", out.String())
	}

	out.Reset()
	if err := run(ctx, []string{"help"}, &out); err != nil {
		t.Fatalf("run(help) error: %v", err)
	}
	if !strings.Contains(out.String(), "lib-bump") || !strings.Contains(out.String(), "go-upgrade") {
		t.Fatalf("unexpected help output: %q", out.String())
	}

	if err := run(ctx, []string{"unknown-cmd"}, &out); err == nil {
		t.Fatal("expected error for unknown subcommand")
	}
	if err := run(ctx, []string{"go-upgrade"}, &out); err == nil {
		t.Fatal("expected error when --go-version is missing")
	}

	// Build a minimal single-module workspace to exercise plan, bump, verify, and tag-plan via CLI.
	tmpRoot := t.TempDir()
	svcDir := filepath.Join(tmpRoot, "services", "alpha")
	if err := os.MkdirAll(svcDir, 0o750); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	write := func(rel, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(tmpRoot, filepath.FromSlash(rel)), []byte(body), 0o600); err != nil {
			t.Fatalf("write %s: %v", rel, err)
		}
	}
	write("services/alpha/go.mod", "module github.com/ladrost/princesspink/services/alpha\n\ngo 1.27.5\n")
	write("services/alpha/VERSION", "0.1.0\n")
	write("services/alpha/README.md", "- **Service Version:** [`VERSION`](VERSION) (`0.1.0`, release tag format `alpha/v<VERSION>`)\n- **Go Baseline:** Go 1.27.5+\n")
	write("services/alpha/CHANGELOG.md", "# Changelog\n\n## [Unreleased]\n\n## [0.1.0] - 2026-12-20\n\n### Added\n\n- Init.\n\n[Unreleased]: https://github.com/ladrost/princesspink/compare/alpha/v0.1.0...HEAD\n[0.1.0]: https://github.com/ladrost/princesspink/releases/tag/alpha/v0.1.0\n")
	write("services/alpha/Dockerfile", "FROM --platform=$BUILDPLATFORM golang:1.27.5-trixie AS builder\nARG SERVICE_VERSION=0.1.0\nFROM gcr.io/distroless/static-debian13:nonroot\n")

	out.Reset()
	if err := run(ctx, []string{"plan", "--root", tmpRoot}, &out); err != nil {
		t.Fatalf("run(plan) error: %v", err)
	}
	if !strings.Contains(out.String(), "services/alpha") {
		t.Fatalf("plan missing services/alpha: %s", out.String())
	}

	reportFile := filepath.Join(tmpRoot, "report.json")
	summaryFile := filepath.Join(tmpRoot, "summary.md")
	out.Reset()
	if err := run(ctx, []string{"bump", "--root", tmpRoot, "--module", "services/alpha", "--force-bump", "--format", "json", "--report-file", reportFile, "--summary-file", summaryFile, "--note", "Smoke bump."}, &out); err != nil {
		t.Fatalf("run(bump) error: %v", err)
	}
	repBytes, err := os.ReadFile(reportFile)
	if err != nil || !strings.Contains(string(repBytes), `"new_version": "0.1.1"`) {
		t.Fatalf("report file missing 0.1.1: err=%v body=%s", err, string(repBytes))
	}
	sumBytes, err := os.ReadFile(summaryFile)
	if err != nil || !strings.Contains(string(sumBytes), "make tag-missing") {
		t.Fatalf("summary file missing next steps: err=%v body=%s", err, string(sumBytes))
	}

	out.Reset()
	if err := run(ctx, []string{"verify", "--root", tmpRoot, "--strict"}, &out); err != nil {
		t.Fatalf("run(verify --strict) error: %v\nout=%s", err, out.String())
	}

	out.Reset()
	if err := run(ctx, []string{"tag-plan", "--root", tmpRoot, "--format", "commands"}, &out); err != nil {
		t.Fatalf("run(tag-plan) error: %v", err)
	}
	if !strings.Contains(out.String(), "make tag SERVICE=alpha") {
		t.Fatalf("tag-plan missing make tag SERVICE=alpha: %s", out.String())
	}
}
