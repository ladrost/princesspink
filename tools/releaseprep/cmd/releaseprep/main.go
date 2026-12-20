// SPDX-License-Identifier: BSD-3-Clause

// Command releaseprep automates multi-module version preparation, libs/*
// dependency propagation, Go toolchain upgrades, and release consistency checks
// across PrincessPink's standalone Go modules (ADR-0008, ADR-0009, ADR-0011,
// ADR-0014, ADR-0023).
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/ladrost/princesspink/tools/releaseprep/internal/releaseprep"
)

// Build metadata injected at link time by root Makefile via -ldflags.
var (
	// Version is the semantic version read from tools/releaseprep/VERSION.
	Version = "0.0.0-dev"

	// Commit is the short Git commit SHA of the build.
	Commit = "unknown"

	// BuildDate is the UTC RFC 3339 timestamp of the build.
	BuildDate = "unknown"
)

type stringSliceFlag []string

func (s *stringSliceFlag) String() string {
	return strings.Join(*s, ",")
}

func (s *stringSliceFlag) Set(val string) error {
	*s = append(*s, val)
	return nil
}

func main() {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	defer cancel()

	if err := run(ctx, os.Args[1:], os.Stdout); err != nil {
		if _, wErr := fmt.Fprintf(os.Stderr, "releaseprep: %v\n", err); wErr != nil {
			os.Exit(1)
		}
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, stdout io.Writer) error {
	if len(args) == 0 {
		return printUsage(stdout)
	}

	switch args[0] {
	case "plan":
		return runPlanCmd(ctx, args[1:], stdout)
	case "lib-bump":
		return runLibBumpCmd(ctx, args[1:], stdout)
	case "go-upgrade":
		return runGoUpgradeCmd(ctx, args[1:], stdout)
	case "sync-changed":
		return runSyncChangedCmd(ctx, args[1:], stdout)
	case "bump":
		return runBumpCmd(ctx, args[1:], stdout)
	case "verify":
		return runVerifyCmd(ctx, args[1:], stdout)
	case "tag-plan":
		return runTagPlanCmd(ctx, args[1:], stdout)
	case "version":
		_, err := fmt.Fprintf(stdout, "releaseprep %s (commit=%s, built=%s)\n", Version, Commit, BuildDate)
		return err
	case "-h", "--help", "help":
		return printUsage(stdout)
	default:
		return fmt.Errorf("unknown subcommand %q (expected plan, lib-bump, go-upgrade, sync-changed, bump, verify, tag-plan, or version)", args[0])
	}
}

func printUsage(w io.Writer) error {
	_, err := fmt.Fprintln(w, `Usage: releaseprep <subcommand> [flags]

Subcommands:
  plan          Inspect workspace DAG, tag status, and outdated libs/* pins
  lib-bump      Propagate one or more libs/* versions to affected modules
  go-upgrade    Upgrade Go version across go.mod, Dockerfiles, workflows, and modules
  sync-changed  Prepare new versions for modules changed since their last Git tag
  bump          Prepare new versions for explicitly named modules
  verify        Verify VERSION, go.mod, README.md, CHANGELOG.md, and Dockerfile consistency
  tag-plan      Print topological release tag commands for untagged modules
  version       Print embedded build metadata`)
	return err
}

func bindCommonFlags(fs *flag.FlagSet, common *releaseprep.CommonOptions, format, reportFile, summaryFile *string) {
	fs.StringVar(&common.RootDir, "root", ".", "Repository root directory")
	fs.StringVar(&common.Date, "date", "", "Release date YYYY-MM-DD for CHANGELOG.md headings (defaults to UTC today)")
	fs.StringVar(&common.RepoURL, "repo-url", releaseprep.DefaultRepoURL, "GitHub repository base URL")
	fs.StringVar((*string)(&common.Bump), "bump", string(releaseprep.BumpPatch), "Semantic version increment: patch, minor, or major")
	fs.StringVar(&common.Section, "section", "Changed", "Keep a Changelog subsection heading")
	fs.StringVar(&common.Note, "note", "", "Optional additional Keep a Changelog bullet")
	fs.StringVar(&common.IssueRef, "issue", "", "Optional issue or PR reference (for example, #255)")
	fs.BoolVar(&common.DryRun, "dry-run", false, "Preview changes without modifying files")
	fs.IntVar(&common.Jobs, "jobs", 4, "Maximum concurrent go get / go mod tidy workers")
	fs.BoolVar(&common.ForceBump, "force-bump", false, "Increment VERSION even if current VERSION has no Git tag yet")
	fs.StringVar(format, "format", "text", "Output format: text, markdown, or json")
	fs.StringVar(reportFile, "report-file", "", "Optional file path to also write the formatted report")
	fs.StringVar(summaryFile, "summary-file", "", "Optional file path to always write a Markdown summary")
}

func emitReport(stdout io.Writer, report releaseprep.Report, format, reportFile, summaryFile string) error {
	if err := releaseprep.WriteReport(stdout, report, format); err != nil {
		return err
	}
	if strings.TrimSpace(reportFile) != "" {
		var buf strings.Builder
		if err := releaseprep.WriteReport(&buf, report, format); err != nil {
			return err
		}
		cleanPath := filepath.Clean(strings.TrimSpace(reportFile))
		if err := os.WriteFile(cleanPath, []byte(buf.String()), 0o600); err != nil {
			return fmt.Errorf("write report file %s: %w", cleanPath, err)
		}
	}
	if strings.TrimSpace(summaryFile) != "" {
		var mdBuf strings.Builder
		if err := releaseprep.WriteReport(&mdBuf, report, "markdown"); err != nil {
			return err
		}
		cleanSummary := filepath.Clean(strings.TrimSpace(summaryFile))
		if err := os.WriteFile(cleanSummary, []byte(mdBuf.String()), 0o600); err != nil {
			return fmt.Errorf("write summary file %s: %w", cleanSummary, err)
		}
	}
	return nil
}

func runPlanCmd(ctx context.Context, args []string, stdout io.Writer) error {
	fs := flag.NewFlagSet("plan", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	var opts releaseprep.PlanOptions
	var format string
	fs.StringVar(&opts.RootDir, "root", ".", "Repository root directory")
	fs.StringVar(&opts.RepoURL, "repo-url", releaseprep.DefaultRepoURL, "GitHub repository base URL")
	fs.StringVar(&format, "format", "text", "Output format: text or json")
	if err := fs.Parse(args); err != nil {
		return fmt.Errorf("parse plan flags: %w", err)
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("unexpected positional arguments: %v", fs.Args())
	}

	plan, err := releaseprep.RunPlan(ctx, opts)
	if err != nil {
		return err
	}
	return releaseprep.WritePlan(stdout, plan, format)
}

func runLibBumpCmd(ctx context.Context, args []string, stdout io.Writer) error {
	fs := flag.NewFlagSet("lib-bump", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	var opts releaseprep.LibBumpOptions
	var libs stringSliceFlag
	var format string
	var reportFile string
	var summaryFile string

	bindCommonFlags(fs, &opts.CommonOptions, &format, &reportFile, &summaryFile)
	fs.Var(&libs, "lib", "Library path with optional @X.Y.Z version (repeatable or comma-separated)")
	fs.BoolVar(&opts.AllLibs, "all-libs", false, "Propagate all libs/* modules at their current VERSION")
	fs.StringVar(&opts.Scope, "scope", "services", "Target module kinds: services, tools, libs, services,tools, or all")
	fs.IntVar(&opts.Layer, "layer", -1, "Restrict updates to a single topological layer when >= 0")
	fs.BoolVar(&opts.DirectOnly, "direct-only", false, "Ignore indirect require entries in downstream go.mod files")
	fs.BoolVar(&opts.SkipGoGet, "skip-go-get", false, "Update VERSION/README/CHANGELOG/Dockerfile without running go get")
	fs.StringVar(&opts.GoProxy, "goproxy", "", "Optional GOPROXY override (for example, direct) for go get")
	if err := fs.Parse(args); err != nil {
		return fmt.Errorf("parse lib-bump flags: %w", err)
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("unexpected positional arguments: %v", fs.Args())
	}
	opts.Libs = libs

	report, err := releaseprep.RunLibBump(ctx, opts)
	if err != nil {
		return err
	}
	return emitReport(stdout, report, format, reportFile, summaryFile)
}

func runGoUpgradeCmd(ctx context.Context, args []string, stdout io.Writer) error {
	fs := flag.NewFlagSet("go-upgrade", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	var opts releaseprep.GoUpgradeOptions
	var format string
	var reportFile string
	var summaryFile string

	bindCommonFlags(fs, &opts.CommonOptions, &format, &reportFile, &summaryFile)
	fs.StringVar(&opts.GoVersion, "go-version", "", "Target Go toolchain version (for example, 1.28.0)")
	fs.StringVar(&opts.Toolchain, "toolchain", "none", "Target go.mod toolchain directive (none or go1.XX.Y)")
	fs.StringVar(&opts.Scope, "scope", "services", "Module kinds receiving VERSION/README/CHANGELOG bumps (services, tools, libs, services,tools, all, or none)")
	fs.StringVar(&opts.GoModScope, "go-mod-scope", "all", "Module kinds receiving go.mod Go directive updates")
	fs.IntVar(&opts.Layer, "layer", -1, "Restrict module bumps to a single topological layer when >= 0")
	fs.StringVar(&opts.DockerDistro, "docker-distro", "", "Optional Debian builder image suffix override (for example, trixie)")
	fs.BoolVar(&opts.UpdateRepoFiles, "update-repo-files", true, "Update .github/workflows/*.yml, templates, .golangci.yml, and qodana.yaml")
	fs.BoolVar(&opts.SkipTidy, "skip-tidy", false, "Edit go.mod directives without invoking go mod tidy")
	if err := fs.Parse(args); err != nil {
		return fmt.Errorf("parse go-upgrade flags: %w", err)
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("unexpected positional arguments: %v", fs.Args())
	}
	if strings.TrimSpace(opts.GoVersion) == "" {
		return errors.New("--go-version is required")
	}

	report, err := releaseprep.RunGoUpgrade(ctx, opts)
	if err != nil {
		return err
	}
	return emitReport(stdout, report, format, reportFile, summaryFile)
}

func runSyncChangedCmd(ctx context.Context, args []string, stdout io.Writer) error {
	fs := flag.NewFlagSet("sync-changed", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	var opts releaseprep.SyncChangedOptions
	var format string
	var reportFile string
	var summaryFile string

	bindCommonFlags(fs, &opts.CommonOptions, &format, &reportFile, &summaryFile)
	fs.StringVar(&opts.Scope, "scope", "services", "Module kinds to inspect: services, tools, libs, services,tools, or all")
	fs.BoolVar(&opts.IncludeUntagged, "include-untagged", false, "Also normalize metadata for modules without an existing Git tag")
	if err := fs.Parse(args); err != nil {
		return fmt.Errorf("parse sync-changed flags: %w", err)
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("unexpected positional arguments: %v", fs.Args())
	}

	report, err := releaseprep.RunSyncChanged(ctx, opts)
	if err != nil {
		return err
	}
	return emitReport(stdout, report, format, reportFile, summaryFile)
}

func runBumpCmd(ctx context.Context, args []string, stdout io.Writer) error {
	fs := flag.NewFlagSet("bump", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	var opts releaseprep.BumpOptions
	var modules stringSliceFlag
	var format string
	var reportFile string
	var summaryFile string

	bindCommonFlags(fs, &opts.CommonOptions, &format, &reportFile, &summaryFile)
	fs.Var(&modules, "module", "Explicit module path or name (repeatable or comma-separated)")
	if err := fs.Parse(args); err != nil {
		return fmt.Errorf("parse bump flags: %w", err)
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("unexpected positional arguments: %v", fs.Args())
	}
	opts.Modules = modules

	report, err := releaseprep.RunBump(ctx, opts)
	if err != nil {
		return err
	}
	return emitReport(stdout, report, format, reportFile, summaryFile)
}

func runVerifyCmd(ctx context.Context, args []string, stdout io.Writer) error {
	fs := flag.NewFlagSet("verify", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	var opts releaseprep.VerifyOptions
	var format string
	fs.StringVar(&opts.RootDir, "root", ".", "Repository root directory")
	fs.StringVar(&opts.RepoURL, "repo-url", releaseprep.DefaultRepoURL, "GitHub repository base URL")
	fs.BoolVar(&opts.Strict, "strict", false, "Treat advisory hygiene warnings as errors")
	fs.BoolVar(&opts.AllowUnreleased, "allow-unreleased", false, "Allow modules with ## [Unreleased] and no dated VERSION heading")
	fs.StringVar(&format, "format", "text", "Output format: text or json")
	if err := fs.Parse(args); err != nil {
		return fmt.Errorf("parse verify flags: %w", err)
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("unexpected positional arguments: %v", fs.Args())
	}

	verifyReport, err := releaseprep.RunVerify(ctx, opts)
	if err != nil {
		return err
	}
	if wErr := releaseprep.WriteVerifyReport(stdout, verifyReport, format); wErr != nil {
		return wErr
	}
	if !verifyReport.Passed {
		return errors.New("release metadata verification failed")
	}
	return nil
}

func runTagPlanCmd(ctx context.Context, args []string, stdout io.Writer) error {
	fs := flag.NewFlagSet("tag-plan", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	var opts releaseprep.TagPlanOptions
	var format string
	fs.StringVar(&opts.RootDir, "root", ".", "Repository root directory")
	fs.StringVar(&opts.Scope, "scope", "all", "Module kinds to include: all, libs, tools, or services")
	fs.BoolVar(&opts.IncludeTagged, "include-tagged", false, "Include modules whose current VERSION already has a Git tag")
	fs.StringVar(&format, "format", "commands", "Output format: commands, tags, or json")
	if err := fs.Parse(args); err != nil {
		return fmt.Errorf("parse tag-plan flags: %w", err)
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("unexpected positional arguments: %v", fs.Args())
	}

	tagReport, err := releaseprep.RunTagPlan(ctx, opts)
	if err != nil {
		return err
	}
	return releaseprep.WriteTagPlanReport(stdout, tagReport, format)
}
