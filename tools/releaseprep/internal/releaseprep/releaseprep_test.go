// SPDX-License-Identifier: BSD-3-Clause

package releaseprep

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
)

type recordedCmd struct {
	WorkDir  string
	ExtraEnv []string
	Program  string
	Args     []string
}

type fakeRunner struct {
	mu          sync.Mutex
	realGo      ExecRunner
	tags        map[string]bool
	dirtyPaths  map[string]bool
	tagGoMod    map[string]string
	goModDiffs  map[string]string
	cmds        []recordedCmd
	failGoGet   bool
	noGitRepo   bool
	goModCalls  int
	goTidyCalls int
}

func newFakeRunner() *fakeRunner {
	return &fakeRunner{
		tags:       make(map[string]bool),
		dirtyPaths: make(map[string]bool),
		tagGoMod:   make(map[string]string),
		goModDiffs: make(map[string]string),
	}
}

func (f *fakeRunner) Run(ctx context.Context, workDir string, extraEnv []string, program string, args ...string) ([]byte, error) {
	f.mu.Lock()
	f.cmds = append(f.cmds, recordedCmd{
		WorkDir:  workDir,
		ExtraEnv: slices.Clone(extraEnv),
		Program:  program,
		Args:     slices.Clone(args),
	})
	failGoGet := f.failGoGet
	noGit := f.noGitRepo
	f.mu.Unlock()

	switch program {
	case "go":
		if len(args) >= 2 && args[0] == "mod" && args[1] == "edit" {
			f.mu.Lock()
			f.goModCalls++
			f.mu.Unlock()
			return f.realGo.Run(ctx, workDir, extraEnv, "go", args...)
		}
		if len(args) >= 2 && args[0] == "mod" && args[1] == "tidy" {
			f.mu.Lock()
			f.goTidyCalls++
			f.mu.Unlock()
			return nil, nil
		}
		if len(args) >= 1 && args[0] == "get" {
			if failGoGet {
				return nil, errors.New("simulated proxy 404")
			}
			for _, pkg := range args[1:] {
				if _, err := f.realGo.Run(ctx, workDir, extraEnv, "go", "mod", "edit", "-require="+pkg); err != nil {
					return nil, err
				}
			}
			return nil, nil
		}
		return f.realGo.Run(ctx, workDir, extraEnv, program, args...)

	case "git":
		if noGit {
			return nil, errors.New("not a git repository")
		}
		if len(args) >= 2 && args[0] == "rev-parse" && args[1] == "--is-inside-work-tree" {
			return []byte("true\n"), nil
		}
		if len(args) >= 2 && args[0] == "tag" && args[1] == "--list" {
			f.mu.Lock()
			var list []string
			for t := range f.tags {
				list = append(list, t)
			}
			f.mu.Unlock()
			slices.Sort(list)
			return []byte(strings.Join(list, "\n") + "\n"), nil
		}
		if len(args) >= 4 && args[0] == "diff" && args[1] == "--quiet" {
			modPath := args[len(args)-1]
			f.mu.Lock()
			dirty := f.dirtyPaths[modPath]
			f.mu.Unlock()
			if dirty {
				return nil, errors.New("exit status 1")
			}
			return nil, nil
		}
		if len(args) >= 3 && args[0] == "diff" && args[1] != "--quiet" {
			modFile := args[len(args)-1]
			f.mu.Lock()
			diff := f.goModDiffs[modFile]
			f.mu.Unlock()
			return []byte(diff), nil
		}
		if len(args) >= 2 && args[0] == "status" {
			modPath := args[len(args)-1]
			f.mu.Lock()
			dirty := f.dirtyPaths[modPath]
			f.mu.Unlock()
			if dirty {
				return []byte(" M " + modPath + "/go.mod\n"), nil
			}
			return nil, nil
		}
		if len(args) >= 2 && args[0] == "show" {
			f.mu.Lock()
			out := f.tagGoMod[args[1]]
			f.mu.Unlock()
			return []byte(out), nil
		}
		return nil, nil
	default:
		return nil, fmt.Errorf("unexpected command %q", program)
	}
}

func writeTestFile(t *testing.T, root, rel, content string) {
	t.Helper()
	full := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(full), 0o750); err != nil {
		t.Fatalf("mkdir %s: %v", rel, err)
	}
	if err := os.WriteFile(full, []byte(content), 0o600); err != nil {
		t.Fatalf("write %s: %v", rel, err)
	}
}

func readTestFile(t *testing.T, root, rel string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
	if err != nil {
		t.Fatalf("read %s: %v", rel, err)
	}
	return string(b)
}

func buildSyntheticWorkspace(t *testing.T, serviceCount int) (string, *fakeRunner) {
	t.Helper()
	root := t.TempDir()
	runner := newFakeRunner()

	// Create 3-layer libs/* DAG:
	//   Layer 0: libs/config (0.1.2), libs/crypto (0.1.5), libs/uuid (0.1.3)
	//   Layer 1: libs/logging (0.1.5 -> config, uuid)
	//   Layer 2: libs/proto (0.2.2 -> config, logging)
	type libSeed struct {
		name string
		ver  string
		reqs string
	}
	libs := []libSeed{
		{name: "config", ver: "0.1.2"},
		{name: "crypto", ver: "0.1.5"},
		{name: "uuid", ver: "0.1.3"},
		{
			name: "logging",
			ver:  "0.1.5",
			reqs: "\nrequire (\n\tgithub.com/ladrost/princesspink/libs/config v0.1.2\n\tgithub.com/ladrost/princesspink/libs/uuid v0.1.3\n)\n",
		},
		{
			name: "proto",
			ver:  "0.2.2",
			reqs: "\nrequire (\n\tgithub.com/ladrost/princesspink/libs/config v0.1.2\n\tgithub.com/ladrost/princesspink/libs/logging v0.1.5\n)\n",
		},
	}

	for _, l := range libs {
		dir := "libs/" + l.name
		writeTestFile(t, root, dir+"/go.mod", fmt.Sprintf("module github.com/ladrost/princesspink/%s\n\ngo 1.27.5\n%s", dir, l.reqs))
		writeTestFile(t, root, dir+"/VERSION", l.ver+"\n")
		writeTestFile(t, root, dir+"/README.md", fmt.Sprintf(
			"# `%s`\n\n- **Module Version:** [`VERSION`](VERSION) (`%s`, Go module tag format `%s/v<VERSION>`)\n- **Go Baseline:** Go 1.27.5+\n",
			dir, l.ver, dir,
		))
		writeTestFile(t, root, dir+"/CHANGELOG.md", fmt.Sprintf(
			"# Changelog — `%s`\n\n## [Unreleased]\n\n<!-- Move entries into a dated release section when bumping %s/VERSION. -->\n\n## [%s] - 2026-12-17\n\n### Changed\n\n- Baseline release.\n\n[Unreleased]: https://github.com/ladrost/princesspink/compare/%s/v%s...HEAD\n[%s]: https://github.com/ladrost/princesspink/releases/tag/%s/v%s\n",
			dir, dir, l.ver, dir, l.ver, l.ver, dir, l.ver,
		))
		runner.tags[dir+"/v"+l.ver] = true
	}

	// Create tools/refdata depending on libs/crypto v0.1.4 (intentionally 1 behind 0.1.5).
	writeTestFile(t, root, "tools/refdata/go.mod", "module github.com/ladrost/princesspink/tools/refdata\n\ngo 1.27.5\n\nrequire github.com/ladrost/princesspink/libs/crypto v0.1.4\n")
	writeTestFile(t, root, "tools/refdata/VERSION", "0.1.0\n")
	writeTestFile(t, root, "tools/refdata/README.md", "# `tools/refdata`\n\n- **Module Version:** [`VERSION`](VERSION) (`0.1.0`, release tag format `tools/refdata/v<VERSION>`)\n- **Go Baseline:** Go 1.27.5+\n")
	writeTestFile(t, root, "tools/refdata/CHANGELOG.md", "# Changelog — `tools/refdata`\n\n## [Unreleased]\n\n## [0.1.0] - 2026-12-17\n\n### Added\n\n- Initial.\n\n[Unreleased]: https://github.com/ladrost/princesspink/compare/tools/refdata/v0.1.0...HEAD\n[0.1.0]: https://github.com/ladrost/princesspink/releases/tag/tools/refdata/v0.1.0\n")
	runner.tags["tools/refdata/v0.1.0"] = true

	// Create N microservices simulating Phase 4 scale:
	// even indices depend on libs/crypto v0.1.4 + libs/config v0.1.2;
	// odd indices depend on libs/proto v0.2.2 + libs/logging v0.1.5.
	for i := range serviceCount {
		svc := fmt.Sprintf("svc-%02d", i+1)
		dir := "services/" + svc
		ver := "0.1.2"

		var reqs string
		if i%2 == 0 {
			reqs = "\nrequire (\n\tgithub.com/ladrost/princesspink/libs/config v0.1.2\n\tgithub.com/ladrost/princesspink/libs/crypto v0.1.4\n)\n"
		} else {
			reqs = "\nrequire (\n\tgithub.com/ladrost/princesspink/libs/logging v0.1.5\n\tgithub.com/ladrost/princesspink/libs/proto v0.2.2\n)\n"
		}

		writeTestFile(t, root, dir+"/go.mod", fmt.Sprintf("module github.com/ladrost/princesspink/%s\n\ngo 1.27.5\n%s", dir, reqs))
		writeTestFile(t, root, dir+"/VERSION", ver+"\n")

		switch i {
		case 0:
			// website-service blockquote README variant + CHANGELOG without bottom links.
			writeTestFile(t, root, dir+"/README.md", fmt.Sprintf("# `%s`\n\n> **Current Version:** `%s` (see [`VERSION`](VERSION))\n", svc, ver))
			writeTestFile(t, root, dir+"/CHANGELOG.md", fmt.Sprintf("# Changelog — `%s`\n\n---\n## [Unreleased]\n\n## [%s] - 2026-12-18\n\n### Changed\n\n- Initial release.\n", svc, ver))
		case 1:
			// Service with staged Unreleased items ready for promotion.
			writeTestFile(t, root, dir+"/README.md", fmt.Sprintf("- **Service Version:** [`VERSION`](VERSION) (`%s`, release tag format `%s/v<VERSION>`)\n- **Go Baseline:** Go 1.27.5+\n", ver, svc))
			writeTestFile(t, root, dir+"/CHANGELOG.md", fmt.Sprintf("# Changelog — `%s`\n\n## [Unreleased]\n\n<!-- Move entries into a dated release section when bumping %s/VERSION. -->\n\n### Added\n\n- Added biological curve loader.\n\n## [%s] - 2026-12-18\n\n### Changed\n\n- Initial release.\n\n[Unreleased]: https://github.com/ladrost/princesspink/compare/%s/v%s...HEAD\n[%s]: https://github.com/ladrost/princesspink/releases/tag/%s/v%s\n", svc, dir, ver, svc, ver, ver, svc, ver))
		default:
			writeTestFile(t, root, dir+"/README.md", fmt.Sprintf("- **Service Version:** [`VERSION`](VERSION) (`%s`, release tag format `%s/v<VERSION>`)\n- **Go Baseline:** Go 1.27.5+\n", ver, svc))
			writeTestFile(t, root, dir+"/CHANGELOG.md", fmt.Sprintf("# Changelog — `%s`\n\n## [Unreleased]\n\n<!-- Move entries into a dated release section when bumping %s/VERSION. -->\n\n## [%s] - 2026-12-18\n\n### Changed\n\n- Initial release.\n\n[Unreleased]: https://github.com/ladrost/princesspink/compare/%s/v%s...HEAD\n[%s]: https://github.com/ladrost/princesspink/releases/tag/%s/v%s\n", svc, dir, ver, svc, ver, ver, svc, ver))
		}

		writeTestFile(t, root, dir+"/Dockerfile", fmt.Sprintf("FROM --platform=$BUILDPLATFORM golang:1.27.5-trixie AS builder\nARG SERVICE_NAME=%s\nARG SERVICE_VERSION=%s\nFROM gcr.io/distroless/static-debian13:nonroot\n", svc, ver))
		runner.tags[svc+"/v"+ver] = true
	}

	// Repo-level Go baseline files for go-upgrade verification.
	writeTestFile(t, root, ".github/workflows/ci.yml", "# using explicit Go 1.27.5\nenv:\n  GO_VERSION: '1.27.5'\n")
	writeTestFile(t, root, ".github/workflows/release-service.yml", "env:\n  GO_VERSION: '1.27.5'\n")
	writeTestFile(t, root, ".github/workflows/security.yml", "env:\n  GO_VERSION: '1.27.5'\n")
	writeTestFile(t, root, "docs/templates/lib-README.md", "- **Go Baseline:** Go 1.27.5+ (standalone)\n")
	writeTestFile(t, root, "docs/templates/service-README.md", "- **Go Baseline:** Go 1.27.5+ (standalone)\n")
	writeTestFile(t, root, "qodana.yaml", "# Run Qodana for Go in native mode so analysis uses the Go 1.27.5+ toolchain\n")
	writeTestFile(t, root, ".golangci.yml", "# alongside Go 1.27+ security\n")
	writeTestFile(t, root, "AGENTS.md", "- **Go Baseline:** Go 1.27.5+\n")

	return root, runner
}

func TestSemVerAndGoVersion(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		input   string
		want    string
		wantErr bool
	}{
		{name: "valid zero minor", input: "0.1.4", want: "0.1.4"},
		{name: "valid zero major", input: "0.0.0", want: "0.0.0"},
		{name: "valid double digits", input: "12.34.56", want: "12.34.56"},
		{name: "reject v prefix", input: "v0.1.4", wantErr: true},
		{name: "reject leading zero", input: "01.2.3", wantErr: true},
		{name: "reject two parts", input: "1.2", wantErr: true},
		{name: "reject prerelease", input: "1.2.3-rc1", wantErr: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := ParseSemVer(tc.input)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("ParseSemVer(%q) succeeded (%v), want error", tc.input, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("ParseSemVer(%q) unexpected error: %v", tc.input, err)
			}
			if got.String() != tc.want {
				t.Fatalf("ParseSemVer(%q) = %s, want %s", tc.input, got.String(), tc.want)
			}
		})
	}

	if _, err := ParseBumpLevel("invalid"); err == nil {
		t.Fatal("ParseBumpLevel(invalid) expected error")
	}
	if _, err := ParseGoVersion("0.9.0"); err == nil {
		t.Fatal("ParseGoVersion(0.9.0) expected error")
	}
}

func TestUpdateREADMEVariants(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		input   string
		newVer  string
		newGo   string
		updVer  bool
		updGo   bool
		wantSub []string
		wantErr bool
	}{
		{
			name:    "service version and go baseline",
			input:   "- **Service Version:** [`VERSION`](VERSION) (`0.1.4`, release tag format `user-admin/v<VERSION>`)\n- **Go Baseline:** Go 1.27.5+ (standalone)\n",
			newVer:  "0.1.5",
			newGo:   "1.28.0",
			updVer:  true,
			updGo:   true,
			wantSub: []string{"(`0.1.5`, release tag format", "Go 1.28.0+ (standalone)"},
		},
		{
			name:    "website blockquote current version",
			input:   "> **Current Version:** `0.1.4` (see [`VERSION`](VERSION))\n",
			newVer:  "0.1.5",
			updVer:  true,
			wantSub: []string{"> **Current Version:** `0.1.5` (see [`VERSION`](VERSION))"},
		},
		{
			name:    "module version with v prefix preserved",
			input:   "- **Module Version:** [`VERSION`](VERSION) (`v0.2.2`, Go module tag format `libs/proto/v<VERSION>`)\n",
			newVer:  "0.2.3",
			updVer:  true,
			wantSub: []string{"(`v0.2.3`, Go module tag format"},
		},
		{
			name:    "missing version header fails",
			input:   "# Empty README\n\nNo version header here.\n",
			newVer:  "0.1.1",
			updVer:  true,
			wantErr: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			out, _, _, _, err := updateREADME(tc.input, tc.newVer, tc.newGo, tc.updVer, tc.updGo)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("updateREADME() succeeded, want error")
				}
				return
			}
			if err != nil {
				t.Fatalf("updateREADME() error: %v", err)
			}
			for _, sub := range tc.wantSub {
				if !strings.Contains(out, sub) {
					t.Fatalf("updated README missing %q:\n%s", sub, out)
				}
			}
		})
	}
}

func TestUpdateCHANGELOGIdempotencyAndPromotion(t *testing.T) {
	t.Parallel()

	initial := `# Changelog — services/demo

## [Unreleased]

<!-- Move entries into a dated release section when bumping services/demo/VERSION. -->

### Added

- Added new field.

## [0.1.0] - 2026-12-10

### Added

- Initial release.

[Unreleased]: https://github.com/ladrost/princesspink/compare/demo/v0.1.0...HEAD
[0.1.0]: https://github.com/ladrost/princesspink/releases/tag/demo/v0.1.0
`

	first, changed, err := updateCHANGELOG(
		initial,
		"demo/",
		DefaultRepoURL,
		SemVer{0, 1, 1},
		"2026-12-20",
		"Changed",
		[]string{"Bumped `libs/crypto` to `v0.1.5`."},
	)
	if err != nil || !changed {
		t.Fatalf("first updateCHANGELOG failed: changed=%v err=%v", changed, err)
	}
	if !strings.Contains(first, "## [0.1.1] - 2026-12-20") {
		t.Fatalf("missing dated 0.1.1 heading:\n%s", first)
	}
	if !strings.Contains(first, "- Added new field.") || !strings.Contains(first, "- Bumped `libs/crypto` to `v0.1.5`.") {
		t.Fatalf("missing promoted or new bullets:\n%s", first)
	}
	if !strings.Contains(first, "[Unreleased]: https://github.com/ladrost/princesspink/compare/demo/v0.1.1...HEAD") {
		t.Fatalf("unreleased link not updated:\n%s", first)
	}
	if !strings.Contains(first, "[0.1.1]: https://github.com/ladrost/princesspink/compare/demo/v0.1.0...demo/v0.1.1") {
		t.Fatalf("0.1.1 compare link missing:\n%s", first)
	}

	// Re-run on the same untagged 0.1.1 with a second bullet: must merge without duplicates.
	second, changed, err := updateCHANGELOG(
		first,
		"demo/",
		DefaultRepoURL,
		SemVer{0, 1, 1},
		"2026-12-20",
		"Changed",
		[]string{
			"Bumped `libs/crypto` to `v0.1.5`.",
			"Bumped `libs/uuid` to `v0.1.4`.",
		},
	)
	if err != nil || !changed {
		t.Fatalf("second updateCHANGELOG failed: changed=%v err=%v", changed, err)
	}
	if strings.Count(second, "Bumped `libs/crypto` to `v0.1.5`.") != 1 {
		t.Fatalf("duplicate bullet inserted:\n%s", second)
	}
	if !strings.Contains(second, "Bumped `libs/uuid` to `v0.1.4`.") {
		t.Fatalf("second bullet missing:\n%s", second)
	}
}

func TestWorkspaceDAGAndPlan(t *testing.T) {
	t.Parallel()

	root, runner := buildSyntheticWorkspace(t, 4)
	plan, err := RunPlan(context.Background(), PlanOptions{RootDir: root, Runner: runner})
	if err != nil {
		t.Fatalf("RunPlan() error: %v", err)
	}

	layerByPath := make(map[string]int)
	outdatedByPath := make(map[string][]string)
	for _, m := range plan.Modules {
		layerByPath[m.Path] = m.Layer
		outdatedByPath[m.Path] = m.OutdatedLibs
	}

	if layerByPath["libs/config"] != 0 || layerByPath["libs/crypto"] != 0 || layerByPath["libs/uuid"] != 0 {
		t.Fatalf("expected Layer 0 for leaf libs, got config=%d crypto=%d uuid=%d",
			layerByPath["libs/config"], layerByPath["libs/crypto"], layerByPath["libs/uuid"])
	}
	if layerByPath["libs/logging"] != 1 {
		t.Fatalf("expected libs/logging Layer 1, got %d", layerByPath["libs/logging"])
	}
	if layerByPath["libs/proto"] != 2 {
		t.Fatalf("expected libs/proto Layer 2, got %d", layerByPath["libs/proto"])
	}
	if layerByPath["tools/refdata"] != 3 || layerByPath["services/svc-01"] != 3 {
		t.Fatalf("expected Layer 3 for downstream modules, got refdata=%d svc-01=%d",
			layerByPath["tools/refdata"], layerByPath["services/svc-01"])
	}
	if len(outdatedByPath["services/svc-01"]) != 1 || !strings.Contains(outdatedByPath["services/svc-01"][0], "libs/crypto") {
		t.Fatalf("expected outdated libs/crypto on svc-01, got %v", outdatedByPath["services/svc-01"])
	}
	if len(outdatedByPath["services/svc-02"]) != 0 {
		t.Fatalf("expected zero outdated libs on svc-02, got %v", outdatedByPath["services/svc-02"])
	}
}

func TestLibBumpFiftyServicesDryRunAndApply(t *testing.T) {
	t.Parallel()

	root, runner := buildSyntheticWorkspace(t, 50)
	ctx := context.Background()

	// Dry-run first: must detect 25 even-indexed services and leave disk untouched.
	dryReport, err := RunLibBump(ctx, LibBumpOptions{
		CommonOptions: CommonOptions{
			RootDir: root,
			Date:    "2026-12-20",
			DryRun:  true,
			Runner:  runner,
		},
		Libs:  []string{"libs/crypto"},
		Scope: "services",
		Layer: -1,
	})
	if err != nil {
		t.Fatalf("RunLibBump(dry-run) error: %v", err)
	}
	if len(dryReport.Changes) != 25 {
		t.Fatalf("dry-run expected 25 affected services out of 50, got %d", len(dryReport.Changes))
	}
	if got := strings.TrimSpace(readTestFile(t, root, "services/svc-01/VERSION")); got != "0.1.2" {
		t.Fatalf("dry-run modified VERSION on disk: got %s", got)
	}

	// Real apply across services + tools -> 25 services + 1 tool = 26 modules!
	report, err := RunLibBump(ctx, LibBumpOptions{
		CommonOptions: CommonOptions{
			RootDir:  root,
			Date:     "2026-12-20",
			IssueRef: "#301",
			Jobs:     4,
			Runner:   runner,
		},
		Libs:  []string{"libs/crypto"},
		Scope: "services,tools",
		Layer: -1,
	})
	if err != nil {
		t.Fatalf("RunLibBump(apply) error: %v", err)
	}
	if len(report.Changes) != 26 {
		t.Fatalf("apply expected 26 updated modules (25 services + tools/refdata), got %d", len(report.Changes))
	}

	// Verify svc-01 (website-service README/CHANGELOG variant) updated cleanly.
	if got := strings.TrimSpace(readTestFile(t, root, "services/svc-01/VERSION")); got != "0.1.3" {
		t.Fatalf("svc-01 VERSION = %s, want 0.1.3", got)
	}
	if got := readTestFile(t, root, "services/svc-01/README.md"); !strings.Contains(got, "`0.1.3`") {
		t.Fatalf("svc-01 README not updated:\n%s", got)
	}
	if got := readTestFile(t, root, "services/svc-01/CHANGELOG.md"); !strings.Contains(got, "## [0.1.3] - 2026-12-20") || !strings.Contains(got, "(#301)") {
		t.Fatalf("svc-01 CHANGELOG missing expected 0.1.3 section:\n%s", got)
	}
	if got := readTestFile(t, root, "services/svc-01/Dockerfile"); !strings.Contains(got, "ARG SERVICE_VERSION=0.1.3") {
		t.Fatalf("svc-01 Dockerfile ARG SERVICE_VERSION not updated:\n%s", got)
	}
	if got := readTestFile(t, root, "services/svc-01/go.mod"); !strings.Contains(got, "libs/crypto v0.1.5") {
		t.Fatalf("svc-01 go.mod not updated:\n%s", got)
	}

	// Verify svc-02 (no libs/crypto dependency) remained untouched.
	if got := strings.TrimSpace(readTestFile(t, root, "services/svc-02/VERSION")); got != "0.1.2" {
		t.Fatalf("unaffected svc-02 VERSION changed to %s", got)
	}

	// Idempotency: bump libs/config@0.1.3 on services -> svc-01 already has untagged
	// VERSION=0.1.3, so it MUST keep 0.1.3 and merge the second lib bullet, while
	// warning about Layer 1 libs/logging & Layer 2 libs/proto!
	report2, err := RunLibBump(ctx, LibBumpOptions{
		CommonOptions: CommonOptions{
			RootDir: root,
			Date:    "2026-12-20",
			Runner:  runner,
		},
		Libs:  []string{"libs/config@0.1.3"},
		Scope: "services",
		Layer: -1,
	})
	if err != nil {
		t.Fatalf("second RunLibBump error: %v", err)
	}
	if len(report2.Warnings) == 0 {
		t.Fatal("expected intermediate Layer 1/2 warning when propagating Layer 0 libs/config")
	}
	if got := strings.TrimSpace(readTestFile(t, root, "services/svc-01/VERSION")); got != "0.1.3" {
		t.Fatalf("expected untagged svc-01 VERSION to remain 0.1.3, got %s", got)
	}
	cl := readTestFile(t, root, "services/svc-01/CHANGELOG.md")
	if !strings.Contains(cl, "libs/crypto") || !strings.Contains(cl, "libs/config") {
		t.Fatalf("expected merged libs/crypto and libs/config bullets in svc-01 CHANGELOG:\n%s", cl)
	}

	// Advisory warning & empty non-nil Changes slice when --all-libs is paired with --scope libs.
	allLibsLibsRep, err := RunLibBump(ctx, LibBumpOptions{
		CommonOptions: CommonOptions{
			RootDir: root,
			Date:    "2026-12-20",
			DryRun:  true,
			Runner:  runner,
		},
		AllLibs: true,
		Scope:   "libs",
		Layer:   -1,
	})
	if err != nil {
		t.Fatalf("RunLibBump(all-libs + scope=libs) error: %v", err)
	}
	if allLibsLibsRep.Changes == nil || len(allLibsLibsRep.Changes) != 0 {
		t.Fatalf("expected non-nil empty Changes slice, got %#v", allLibsLibsRep.Changes)
	}
	if len(allLibsLibsRep.Warnings) == 0 || !strings.Contains(allLibsLibsRep.Warnings[0], "--all-libs") {
		t.Fatalf("expected --all-libs advisory warning, got %+v", allLibsLibsRep.Warnings)
	}

	// Verify consistency across the entire 56-module workspace passes cleanly!
	verifyRep, err := RunVerify(ctx, VerifyOptions{RootDir: root, Runner: runner})
	if err != nil {
		t.Fatalf("RunVerify() error: %v", err)
	}
	if !verifyRep.Passed {
		t.Fatalf("RunVerify() failed unexpectedly: %+v", verifyRep.Issues)
	}

	// Verify RunTagPlan finds all 26 newly prepared untagged releases.
	tagPlan, err := RunTagPlan(ctx, TagPlanOptions{RootDir: root, Scope: "all", Runner: runner})
	if err != nil {
		t.Fatalf("RunTagPlan() error: %v", err)
	}
	if len(tagPlan.Entries) != 26 {
		t.Fatalf("RunTagPlan() expected 26 untagged modules, got %d", len(tagPlan.Entries))
	}
}

func TestGoUpgradeWorkflowAndModules(t *testing.T) {
	t.Parallel()

	root, runner := buildSyntheticWorkspace(t, 6)
	ctx := context.Background()

	report, err := RunGoUpgrade(ctx, GoUpgradeOptions{
		CommonOptions: CommonOptions{
			RootDir:  root,
			Date:     "2026-12-20",
			IssueRef: "#350",
			Runner:   runner,
		},
		GoVersion:       "1.28.0",
		Toolchain:       "none",
		Scope:           "services",
		GoModScope:      "all",
		Layer:           -1,
		UpdateRepoFiles: true,
		SkipTidy:        true,
	})
	if err != nil {
		t.Fatalf("RunGoUpgrade() error: %v", err)
	}

	// All 5 libs + 1 tool + 6 services = 12 module entries (services bumped, libs/tool baseline-only).
	if len(report.Changes) != 12 {
		t.Fatalf("expected 12 module changes, got %d", len(report.Changes))
	}
	if len(report.RepoFiles) < 6 {
		t.Fatalf("expected repo baseline files updated, got %v", report.RepoFiles)
	}
	if !slices.Contains(report.ProseDocsToReview, "AGENTS.md") {
		t.Fatalf("expected AGENTS.md in ProseDocsToReview, got %v", report.ProseDocsToReview)
	}

	if got := readTestFile(t, root, ".github/workflows/ci.yml"); !strings.Contains(got, "GO_VERSION: '1.28.0'") {
		t.Fatalf("ci.yml GO_VERSION not upgraded:\n%s", got)
	}
	if got := readTestFile(t, root, "docs/templates/service-README.md"); !strings.Contains(got, "Go 1.28.0+") {
		t.Fatalf("service-README template not upgraded:\n%s", got)
	}
	if got := readTestFile(t, root, "libs/config/go.mod"); !strings.Contains(got, "go 1.28.0") {
		t.Fatalf("libs/config/go.mod not upgraded:\n%s", got)
	}
	if got := readTestFile(t, root, "libs/config/README.md"); !strings.Contains(got, "Go 1.28.0+") {
		t.Fatalf("libs/config/README.md Go Baseline not upgraded:\n%s", got)
	}
	if got := strings.TrimSpace(readTestFile(t, root, "libs/config/VERSION")); got != "0.1.2" {
		t.Fatalf("libs/config VERSION should stay 0.1.2 under Scope=services, got %s", got)
	}
	if got := strings.TrimSpace(readTestFile(t, root, "services/svc-02/VERSION")); got != "0.1.3" {
		t.Fatalf("services/svc-02 VERSION = %s, want 0.1.3", got)
	}
	if got := readTestFile(t, root, "services/svc-02/Dockerfile"); !strings.Contains(got, "golang:1.28.0-trixie") || !strings.Contains(got, "ARG SERVICE_VERSION=0.1.3") {
		t.Fatalf("services/svc-02 Dockerfile not upgraded:\n%s", got)
	}
	if got := readTestFile(t, root, "services/svc-02/CHANGELOG.md"); !strings.Contains(got, "Upgraded Go toolchain baseline from Go `1.27.5` to Go `1.28.0` (#350).") {
		t.Fatalf("services/svc-02 CHANGELOG missing Go upgrade bullet:\n%s", got)
	}

	verifyRep, err := RunVerify(ctx, VerifyOptions{RootDir: root, Runner: runner})
	if err != nil {
		t.Fatalf("RunVerify() after Go upgrade error: %v", err)
	}
	if !verifyRep.Passed {
		t.Fatalf("RunVerify() after Go upgrade failed: %+v", verifyRep.Issues)
	}
}

func TestSyncChangedAndVerifyCatchFailures(t *testing.T) {
	t.Parallel()

	root, runner := buildSyntheticWorkspace(t, 2)
	ctx := context.Background()

	// Simulate Dependabot bumping golang.org/x/crypto in svc-02 since tag svc-02/v0.1.2.
	runner.dirtyPaths["services/svc-02"] = true
	runner.goModDiffs["services/svc-02/go.mod"] = "--- a/services/svc-02/go.mod\n+++ b/services/svc-02/go.mod\n-\tgolang.org/x/crypto v0.61.0\n+\tgolang.org/x/crypto v0.62.0\n"

	report, err := RunSyncChanged(ctx, SyncChangedOptions{
		CommonOptions: CommonOptions{
			RootDir: root,
			Date:    "2026-12-20",
			Runner:  runner,
		},
		Scope: "services",
	})
	if err != nil {
		t.Fatalf("RunSyncChanged() error: %v", err)
	}
	if len(report.Changes) != 1 || report.Changes[0].Path != "services/svc-02" {
		t.Fatalf("expected only services/svc-02 synced, got %+v", report.Changes)
	}
	cl := readTestFile(t, root, "services/svc-02/CHANGELOG.md")
	if !strings.Contains(cl, "Bumped `golang.org/x/crypto` from `v0.61.0` to `v0.62.0`.") {
		t.Fatalf("expected auto-extracted go.mod bullet in CHANGELOG:\n%s", cl)
	}

	// Test explicit RunBump on a library.
	bumpRep, err := RunBump(ctx, BumpOptions{
		CommonOptions: CommonOptions{
			RootDir: root,
			Date:    "2026-12-20",
			Bump:    BumpMinor,
			Note:    "Added releaseprep automation helper.",
			Runner:  runner,
		},
		Modules: []string{"libs/uuid"},
	})
	if err != nil {
		t.Fatalf("RunBump() error: %v", err)
	}
	if len(bumpRep.Changes) != 1 || bumpRep.Changes[0].NewVersion != "0.2.0" {
		t.Fatalf("expected libs/uuid bumped to 0.2.0, got %+v", bumpRep.Changes)
	}

	// Corrupt svc-01 README and verify RunVerify catches it.
	writeTestFile(t, root, "services/svc-01/README.md", "- **Service Version:** [`VERSION`](VERSION) (`9.9.9`)\n")
	vRep, err := RunVerify(ctx, VerifyOptions{RootDir: root, Runner: runner})
	if err != nil {
		t.Fatalf("RunVerify() error: %v", err)
	}
	if vRep.Passed {
		t.Fatal("expected RunVerify() to fail on README/VERSION mismatch")
	}

	// Exercise report formatters cleanly.
	var buf bytes.Buffer
	if err := WriteReport(&buf, report, "markdown"); err != nil || !strings.Contains(buf.String(), "| `services/svc-02` |") {
		t.Fatalf("WriteReport(markdown) unexpected output=%q err=%v", buf.String(), err)
	}
	buf.Reset()
	if err := WriteReport(&buf, bumpRep, "text"); err != nil || !strings.Contains(buf.String(), "libs/uuid") {
		t.Fatalf("WriteReport(text) unexpected output=%q err=%v", buf.String(), err)
	}
}
