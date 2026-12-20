// SPDX-License-Identifier: BSD-3-Clause

package releaseprep

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

// CommonOptions holds shared configuration across mutating release-preparation
// commands.
type CommonOptions struct {
	// RootDir is the path to the repository root (defaults to ".").
	RootDir string

	// Date is the YYYY-MM-DD release date for CHANGELOG headings (defaults to UTC today).
	Date string

	// RepoURL overrides the GitHub base URL used in Keep a Changelog links.
	RepoURL string

	// Bump selects patch, minor, or major SemVer increments (defaults to patch).
	Bump BumpLevel

	// Section names the Keep a Changelog subsection (defaults to "Changed").
	Section string

	// Note appends an optional custom changelog bullet to every updated module.
	Note string

	// IssueRef appends an optional issue or PR reference (for example, "#255").
	IssueRef string

	// DryRun previews planned changes without modifying any file on disk.
	DryRun bool

	// Jobs bounds concurrent go get / go mod tidy invocations (defaults to 4).
	Jobs int

	// ForceBump increments VERSION even if the current VERSION is not yet tagged.
	ForceBump bool

	// Runner overrides the external command runner (defaults to [ExecRunner]).
	Runner CommandRunner
}

// LibBumpOptions configures [RunLibBump] propagation of one or more libs/*
// releases to downstream modules.
type LibBumpOptions struct {
	CommonOptions

	// Libs specifies library paths with optional "@X.Y.Z" pin (for example,
	// "libs/crypto" or "libs/crypto@0.1.5").
	Libs []string

	// AllLibs selects all discovered libs/* modules at their current VERSION.
	AllLibs bool

	// Scope selects downstream module kinds ("services", "tools", "libs",
	// "services,tools", or "all"; defaults to "services").
	Scope string

	// Layer restricts updates to a single topological layer when >= 0.
	Layer int

	// DirectOnly ignores `// indirect` require entries when matching dependencies.
	DirectOnly bool

	// SkipGoGet updates VERSION/README/CHANGELOG/Dockerfile metadata without
	// invoking `go get` or `go mod tidy`.
	SkipGoGet bool

	// GoProxy sets an optional GOPROXY override (for example, "direct") for `go get`.
	GoProxy string
}

// GoUpgradeOptions configures [RunGoUpgrade] workspace Go toolchain upgrades.
type GoUpgradeOptions struct {
	CommonOptions

	// GoVersion is the target Go toolchain version (for example, "1.28.0").
	GoVersion string

	// Toolchain sets `-toolchain=<val>` (defaults to "none").
	Toolchain string

	// Scope selects which modules receive VERSION/README/CHANGELOG bumps
	// ("services", "libs", "tools", "all", or "none"; defaults to "services").
	Scope string

	// GoModScope selects which modules receive `go.mod` directive updates
	// (defaults to "all").
	GoModScope string

	// Layer restricts module bumps to a single topological layer when >= 0.
	Layer int

	// DockerDistro optionally overrides the Debian base image suffix in Dockerfiles
	// (for example, "trixie").
	DockerDistro string

	// UpdateRepoFiles updates .github/workflows/*.yml, docs/templates/*-README.md,
	// .golangci.yml, and qodana.yaml when true.
	UpdateRepoFiles bool

	// SkipTidy updates go.mod directives without invoking `go mod tidy`.
	SkipTidy bool
}

// SyncChangedOptions configures [RunSyncChanged] automatic preparation of
// modules modified since their last Git release tag.
type SyncChangedOptions struct {
	CommonOptions

	// Scope selects module kinds to inspect (defaults to "services").
	Scope string

	// IncludeUntagged also normalizes metadata for modules whose VERSION has no tag yet.
	IncludeUntagged bool
}

// BumpOptions configures [RunBump] explicit version bumps on named modules.
type BumpOptions struct {
	CommonOptions

	// Modules lists explicit module paths (for example, "libs/crypto" or "services/user-admin").
	Modules []string
}

// PlanOptions configures [RunPlan] read-only workspace inspection.
type PlanOptions struct {
	// RootDir is the path to the repository root (defaults to ".").
	RootDir string

	// RepoURL overrides the repository URL.
	RepoURL string

	// Runner overrides the external command runner.
	Runner CommandRunner
}

// VerifyOptions configures [RunVerify] metadata and manifest consistency checks.
type VerifyOptions struct {
	// RootDir is the path to the repository root (defaults to ".").
	RootDir string

	// RepoURL overrides the repository URL.
	RepoURL string

	// Strict elevates warning-level hygiene checks (Go Baseline drift, missing
	// bottom changelog links, stale Dockerfile ARG SERVICE_VERSION) to errors.
	Strict bool

	// AllowUnreleased permits modules whose CHANGELOG.md carries ## [Unreleased]
	// without a dated ## [<VERSION>] - YYYY-MM-DD heading yet.
	AllowUnreleased bool

	// Runner overrides the external command runner.
	Runner CommandRunner
}

// TagPlanOptions configures [RunTagPlan] topological tag discovery.
type TagPlanOptions struct {
	// RootDir is the path to the repository root (defaults to ".").
	RootDir string

	// Scope selects module kinds to include (defaults to "all").
	Scope string

	// IncludeTagged includes modules whose current VERSION already has a Git tag.
	IncludeTagged bool

	// Runner overrides the external command runner.
	Runner CommandRunner
}

// ModuleChange describes the planned or applied updates for a single Go module.
type ModuleChange struct {
	// Path is the workspace-relative module path.
	Path string `json:"path"`

	// Kind classifies the module ("lib", "tool", or "service").
	Kind ModuleKind `json:"kind"`

	// Layer is the module's topological wave layer.
	Layer int `json:"layer"`

	// Action is "bumped", "updated-unreleased", or "baseline-only".
	Action string `json:"action"`

	// OldVersion is the previous VERSION value.
	OldVersion string `json:"old_version"`

	// NewVersion is the prepared VERSION value.
	NewVersion string `json:"new_version"`

	// ReleaseTag is the Git tag corresponding to NewVersion.
	ReleaseTag string `json:"release_tag"`

	// Bullets lists the Keep a Changelog entries added to CHANGELOG.md.
	Bullets []string `json:"bullets,omitempty"`

	// FilesModified lists relative file paths modified inside the module.
	FilesModified []string `json:"files_modified,omitempty"`
}

// Report summarizes the outcome of a releaseprep operation.
type Report struct {
	// Mode identifies the subcommand executed ("lib-bump", "go-upgrade", "sync-changed", "bump").
	Mode string `json:"mode"`

	// DryRun reports whether changes were only simulated without writing files.
	DryRun bool `json:"dry_run"`

	// Date is the release date applied to CHANGELOG headings.
	Date string `json:"date"`

	// TargetGoVersion records the target Go version for go-upgrade runs.
	TargetGoVersion string `json:"target_go_version,omitempty"`

	// Changes lists all affected modules in topological order.
	Changes []ModuleChange `json:"changes"`

	// RepoFiles lists repository-wide files updated (such as workflows and templates).
	RepoFiles []string `json:"repo_files,omitempty"`

	// ProseDocsToReview lists documentation files still referencing the outgoing Go version.
	ProseDocsToReview []string `json:"prose_docs_to_review,omitempty"`

	// Warnings lists non-fatal advisory messages (such as intermediate layer warnings).
	Warnings []string `json:"warnings,omitempty"`
}

// PlanModule summarizes one module's current state inside [WorkspacePlan].
type PlanModule struct {
	// Path is the workspace-relative module path.
	Path string `json:"path"`

	// Kind is "lib", "tool", or "service".
	Kind ModuleKind `json:"kind"`

	// Layer is the topological dependency wave.
	Layer int `json:"layer"`

	// Version is the current VERSION string.
	Version string `json:"version"`

	// GoVersion is the `go` directive in go.mod.
	GoVersion string `json:"go_version"`

	// CurrentTag is the expected release tag for Version.
	CurrentTag string `json:"current_tag"`

	// Status is "TAGGED", "MODIFIED_SINCE_TAG", or "UNRELEASED".
	Status string `json:"status"`

	// OutdatedLibs lists internal libs/* dependencies lagging behind libs/*/VERSION.
	OutdatedLibs []string `json:"outdated_libs,omitempty"`
}

// WorkspacePlan captures the read-only workspace dependency and release snapshot.
type WorkspacePlan struct {
	// RootDir is the cleaned repository root path.
	RootDir string `json:"root_dir"`

	// Modules lists every discovered module in topological order.
	Modules []PlanModule `json:"modules"`
}

// VerifyIssue records a single error or warning discovered by [RunVerify].
type VerifyIssue struct {
	// Module is the module path where the issue occurred.
	Module string `json:"module"`

	// File is the workspace-relative file path.
	File string `json:"file"`

	// Severity is "error" or "warning".
	Severity string `json:"severity"`

	// Message describes the issue and how to fix it.
	Message string `json:"message"`
}

// VerifyReport summarizes all checks performed by [RunVerify].
type VerifyReport struct {
	// Passed reports whether zero error-severity issues were found.
	Passed bool `json:"passed"`

	// ModulesChecked counts the Go modules inspected.
	ModulesChecked int `json:"modules_checked"`

	// Issues lists all errors and warnings encountered.
	Issues []VerifyIssue `json:"issues,omitempty"`
}

// TagEntry describes a single module release tag in [TagPlanReport].
type TagEntry struct {
	// Module is the workspace-relative module path.
	Module string `json:"module"`

	// Kind is "lib", "tool", or "service".
	Kind ModuleKind `json:"kind"`

	// Layer is the topological wave layer.
	Layer int `json:"layer"`

	// Version is the current VERSION string.
	Version string `json:"version"`

	// Tag is the canonical Git tag name.
	Tag string `json:"tag"`

	// AlreadyTagged reports whether Tag already exists locally.
	AlreadyTagged bool `json:"already_tagged"`
}

// TagPlanReport lists ordered release tags and helper commands.
type TagPlanReport struct {
	// Entries lists all matching release tags in topological order.
	Entries []TagEntry `json:"entries"`
}

type libTarget struct {
	Mod       Module
	TargetVer SemVer
}

type moduleUpdateSpec struct {
	Module        Module
	NextVersion   SemVer
	BumpMetadata  bool
	UpdateGoMod   bool
	UpdateGoBase  bool
	UpdateDocker  bool
	GoGetTargets  []string
	SetGoVersion  string
	SetToolchain  string
	SetDistro     string
	ChangelogNote []string
}

func normalizeCommonOptions(opts *CommonOptions) error {
	if strings.TrimSpace(opts.RootDir) == "" {
		opts.RootDir = "."
	}
	if strings.TrimSpace(opts.Date) == "" {
		opts.Date = time.Now().UTC().Format("2006-01-02")
	} else if _, err := time.Parse("2006-01-02", strings.TrimSpace(opts.Date)); err != nil {
		return fmt.Errorf("invalid --date %q (expected YYYY-MM-DD): %w", opts.Date, err)
	}
	if strings.TrimSpace(opts.RepoURL) == "" {
		opts.RepoURL = DefaultRepoURL
	}
	bump, err := ParseBumpLevel(string(opts.Bump))
	if err != nil {
		return err
	}
	opts.Bump = bump
	if strings.TrimSpace(opts.Section) == "" {
		opts.Section = "Changed"
	}
	if opts.Jobs <= 0 {
		opts.Jobs = 4
	}
	if opts.Runner == nil {
		opts.Runner = ExecRunner{}
	}
	return nil
}

// RunPlan inspects the workspace dependency graph, tag status, and outdated
// internal library pins without modifying any file.
func RunPlan(ctx context.Context, opts PlanOptions) (WorkspacePlan, error) {
	if strings.TrimSpace(opts.RootDir) == "" {
		opts.RootDir = "."
	}
	ws, err := discoverWorkspace(ctx, opts.RootDir, opts.RepoURL, opts.Runner)
	if err != nil {
		return WorkspacePlan{}, err
	}

	latestLibs := make(map[string]SemVer)
	for _, m := range ws.Modules {
		if m.Kind == KindLib && m.CurrentVersion != (SemVer{}) {
			latestLibs[m.ImportPath] = m.CurrentVersion
		}
	}

	plan := WorkspacePlan{
		RootDir: ws.RootDir,
		Modules: make([]PlanModule, 0, len(ws.Modules)),
	}
	for _, m := range ws.Modules {
		status := "UNRELEASED"
		if m.CurrentTagExists {
			if m.ChangedSinceTag {
				status = "MODIFIED_SINCE_TAG"
			} else {
				status = "TAGGED"
			}
		}

		var outdated []string
		for _, req := range m.Requires {
			if !req.IsInternalLib {
				continue
			}
			latest, ok := latestLibs[req.Path]
			if !ok {
				continue
			}
			pinned, pErr := ParseSemVer(strings.TrimPrefix(req.Version, "v"))
			if pErr == nil && pinned.Compare(latest) < 0 {
				short := strings.TrimPrefix(req.Path, internalModulePrefix)
				outdated = append(outdated, fmt.Sprintf("%s (%s -> %s)", short, req.Version, latest.Tag()))
			}
		}

		plan.Modules = append(plan.Modules, PlanModule{
			Path:         m.Path,
			Kind:         m.Kind,
			Layer:        m.Layer,
			Version:      m.CurrentVersion.String(),
			GoVersion:    m.GoVersion,
			CurrentTag:   m.CurrentTag,
			Status:       status,
			OutdatedLibs: outdated,
		})
	}
	return plan, nil
}

// RunLibBump propagates one or more libs/* releases across affected downstream
// modules, updating go.mod/go.sum, VERSION, README.md, CHANGELOG.md, and Dockerfile.
func RunLibBump(ctx context.Context, opts LibBumpOptions) (Report, error) {
	if err := normalizeCommonOptions(&opts.CommonOptions); err != nil {
		return Report{}, err
	}
	if strings.TrimSpace(opts.Scope) == "" {
		opts.Scope = "services"
	}
	scopeKinds, err := parseScopeKinds(opts.Scope)
	if err != nil {
		return Report{}, err
	}

	ws, err := discoverWorkspace(ctx, opts.RootDir, opts.RepoURL, opts.Runner)
	if err != nil {
		return Report{}, err
	}

	targets, err := resolveLibTargets(ws, opts.Libs, opts.AllLibs)
	if err != nil {
		return Report{}, err
	}
	targetMap := make(map[string]libTarget, len(targets))
	for _, t := range targets {
		targetMap[t.Mod.Path] = t
	}

	report := Report{
		Mode:    "lib-bump",
		DryRun:  opts.DryRun,
		Date:    opts.Date,
		Changes: []ModuleChange{},
	}

	if opts.AllLibs && scopeKinds[KindLib] {
		report.Warnings = append(report.Warnings,
			"--all-libs targets every libs/* module, so downstream libs/* modules are skipped under --scope; pass explicit upstream --lib <path> values when bumping downstream libs/* layers")
	}

	// Detect intermediate libs/* layers that depend on any target lib at an older
	// version when libs/* are outside the selected scope.
	if !scopeKinds[KindLib] {
		for _, m := range ws.Modules {
			if m.Kind != KindLib {
				continue
			}
			if _, isTarget := targetMap[m.Path]; isTarget {
				continue
			}
			for _, t := range targets {
				if pinned, ok := m.requiresLib(t.Mod.ImportPath, opts.DirectOnly); ok {
					if sv, pErr := ParseSemVer(strings.TrimPrefix(pinned, "v")); pErr == nil && sv.Compare(t.TargetVer) < 0 {
						report.Warnings = append(report.Warnings, fmt.Sprintf(
							"%s (Layer %d) pins %s %s (< %s); for multi-wave Path A cascades run '--scope libs --layer %d' first",
							m.Path, m.Layer, t.Mod.Path, pinned, t.TargetVer.Tag(), m.Layer,
						))
					}
				}
			}
		}
	}

	var specs []moduleUpdateSpec
	for _, m := range ws.Modules {
		if !scopeKinds[m.Kind] {
			continue
		}
		if opts.Layer >= 0 && m.Layer != opts.Layer {
			continue
		}
		if _, isTarget := targetMap[m.Path]; isTarget {
			continue
		}

		var goGetTargets []string
		var bullets []string
		affected := false

		for _, t := range targets {
			pinned, ok := m.requiresLib(t.Mod.ImportPath, opts.DirectOnly)
			if !ok {
				continue
			}
			pinnedSV, pErr := ParseSemVer(strings.TrimPrefix(pinned, "v"))
			if pErr != nil || pinnedSV.Compare(t.TargetVer) < 0 {
				affected = true
				goGetTargets = append(goGetTargets, fmt.Sprintf("%s@%s", t.Mod.ImportPath, t.TargetVer.Tag()))
				bullets = append(bullets, formatLibBumpBullet(t.Mod.Path, pinned, t.TargetVer.Tag(), ws.RepoURL, opts.IssueRef))
				continue
			}

			// Handle the common case where go.mod already received the library bump
			// (for example, manual go get or Dependabot) before VERSION/CHANGELOG were prepared.
			if pinnedSV.Compare(t.TargetVer) == 0 && (!m.CurrentTagExists || m.ChangedSinceTag) {
				if m.CurrentTagExists {
					prevLibVer := pinnedVersionAtTag(ctx, ws.RootDir, m, t.Mod.ImportPath, opts.Runner)
					if prevLibVer != "" && prevLibVer != t.TargetVer.Tag() {
						affected = true
						bullets = append(bullets, formatLibBumpBullet(t.Mod.Path, prevLibVer, t.TargetVer.Tag(), ws.RepoURL, opts.IssueRef))
					}
				} else {
					affected = true
					bullets = append(bullets, formatLibBumpBullet(t.Mod.Path, "", t.TargetVer.Tag(), ws.RepoURL, opts.IssueRef))
				}
			}
		}

		if !affected {
			continue
		}

		if strings.TrimSpace(opts.Note) != "" {
			bullets = append(bullets, cleanIssueNoteSuffix(opts.Note, opts.IssueRef))
		}

		nextVer := determineNextVersion(m, opts.Bump, opts.ForceBump)
		specs = append(specs, moduleUpdateSpec{
			Module:        m,
			NextVersion:   nextVer,
			BumpMetadata:  true,
			UpdateGoMod:   !opts.SkipGoGet && len(goGetTargets) > 0,
			UpdateDocker:  m.HasDockerfile,
			GoGetTargets:  goGetTargets,
			ChangelogNote: bullets,
		})
	}

	var goEnv []string
	if strings.TrimSpace(opts.GoProxy) != "" {
		goEnv = append(goEnv, "GOPROXY="+strings.TrimSpace(opts.GoProxy))
	}

	changes, err := executeModuleUpdates(ctx, ws, specs, opts.CommonOptions, goEnv)
	if err != nil {
		return report, err
	}
	report.Changes = changes
	return report, nil
}

// RunGoUpgrade updates Go toolchain baselines across go.mod manifests, Linux
// Dockerfiles, GitHub Actions workflows, templates, and affected module releases.
func RunGoUpgrade(ctx context.Context, opts GoUpgradeOptions) (report Report, err error) {
	if err = normalizeCommonOptions(&opts.CommonOptions); err != nil {
		return Report{}, err
	}
	newGo, err := ParseGoVersion(opts.GoVersion)
	if err != nil {
		return Report{}, err
	}
	if strings.TrimSpace(opts.Scope) == "" {
		opts.Scope = "services"
	}
	if strings.TrimSpace(opts.GoModScope) == "" {
		opts.GoModScope = "all"
	}
	bumpKinds, err := parseScopeKinds(opts.Scope)
	if err != nil {
		return Report{}, fmt.Errorf("invalid --scope: %w", err)
	}
	goModKinds, err := parseScopeKinds(opts.GoModScope)
	if err != nil {
		return Report{}, fmt.Errorf("invalid --go-mod-scope: %w", err)
	}

	toolchain := strings.TrimSpace(opts.Toolchain)
	if toolchain == "" {
		toolchain = "none"
	} else if toolchain != "none" && !strings.HasPrefix(toolchain, "go") {
		toolchain = "go" + toolchain
	}

	ws, err := discoverWorkspace(ctx, opts.RootDir, opts.RepoURL, opts.Runner)
	if err != nil {
		return Report{}, err
	}

	newGoStr := newGo.String()
	oldBaseline := dominantGoVersion(ws)

	report = Report{
		Mode:            "go-upgrade",
		DryRun:          opts.DryRun,
		Date:            opts.Date,
		TargetGoVersion: newGoStr,
		Changes:         []ModuleChange{},
	}

	root, err := os.OpenRoot(ws.RootDir)
	if err != nil {
		return Report{}, fmt.Errorf("open workspace root %s: %w", ws.RootDir, err)
	}
	defer func() {
		if closeErr := root.Close(); closeErr != nil {
			err = errors.Join(err, fmt.Errorf("close workspace root %s: %w", ws.RootDir, closeErr))
		}
	}()

	var specs []moduleUpdateSpec
	for _, m := range ws.Modules {
		if opts.Layer >= 0 && m.Layer != opts.Layer {
			continue
		}
		inGoModScope := goModKinds[m.Kind]
		inBumpScope := bumpKinds[m.Kind]
		if !inGoModScope && !inBumpScope {
			continue
		}

		goModNeedsUpdate := false
		if inGoModScope {
			if m.GoVersion != newGoStr {
				goModNeedsUpdate = true
			}
			if toolchain == "none" && m.Toolchain != "" {
				goModNeedsUpdate = true
			}
			if toolchain != "none" && m.Toolchain != toolchain {
				goModNeedsUpdate = true
			}
		}

		dockerNeedsUpdate := false
		if m.HasDockerfile && m.DockerGoVersion != "" {
			if m.DockerGoVersion != newGoStr {
				dockerNeedsUpdate = true
			}
			if opts.DockerDistro != "" && strings.TrimPrefix(opts.DockerDistro, "-") != m.DockerDistro {
				dockerNeedsUpdate = true
			}
		}

		readmeGoNeedsUpdate := false
		if readmeBytes, rErr := root.ReadFile(path.Join(m.Path, "README.md")); rErr == nil {
			insp := inspectREADME(string(readmeBytes))
			if insp.HasGoBaseline && insp.FoundGoBaseline != newGoStr {
				readmeGoNeedsUpdate = true
			}
		}

		bumpThisModule := inBumpScope && (goModNeedsUpdate || dockerNeedsUpdate || opts.ForceBump || (m.CurrentTagExists && m.ChangedSinceTag))
		if !goModNeedsUpdate && !dockerNeedsUpdate && !readmeGoNeedsUpdate && !bumpThisModule {
			continue
		}

		oldModuleGo := m.GoVersion
		if oldModuleGo == "" {
			oldModuleGo = oldBaseline
		}

		var bullets []string
		if bumpThisModule {
			var bullet string
			if oldModuleGo != "" && oldModuleGo != newGoStr {
				bullet = fmt.Sprintf("Upgraded Go toolchain baseline from Go `%s` to Go `%s`.", oldModuleGo, newGoStr)
			} else {
				bullet = fmt.Sprintf("Rebuilt and certified release on Go `%s`.", newGoStr)
			}
			bullets = append(bullets, cleanIssueNoteSuffix(bullet, opts.IssueRef))
			if strings.TrimSpace(opts.Note) != "" {
				bullets = append(bullets, cleanIssueNoteSuffix(opts.Note, opts.IssueRef))
			}
		}

		nextVer := m.CurrentVersion
		if bumpThisModule {
			nextVer = determineNextVersion(m, opts.Bump, opts.ForceBump)
		}

		specs = append(specs, moduleUpdateSpec{
			Module:        m,
			NextVersion:   nextVer,
			BumpMetadata:  bumpThisModule,
			UpdateGoMod:   goModNeedsUpdate,
			UpdateGoBase:  readmeGoNeedsUpdate || (bumpThisModule && inGoModScope),
			UpdateDocker:  dockerNeedsUpdate || (bumpThisModule && m.HasDockerfile),
			SetGoVersion:  newGoStr,
			SetToolchain:  toolchain,
			SetDistro:     opts.DockerDistro,
			ChangelogNote: bullets,
		})
	}

	if opts.UpdateRepoFiles {
		if opts.DryRun {
			report.RepoFiles = previewRepoGoFiles(root, newGo)
		} else {
			updatedRepoFiles, rErr := updateRepoGoBaselineFiles(root, newGo)
			if rErr != nil {
				return report, rErr
			}
			report.RepoFiles = updatedRepoFiles
		}
	}

	var goEnv []string
	if opts.SkipTidy {
		goEnv = append(goEnv, "RELEASEPREP_SKIP_TIDY=1")
	}

	changes, err := executeModuleUpdates(ctx, ws, specs, opts.CommonOptions, goEnv)
	if err != nil {
		return report, err
	}
	report.Changes = changes

	if oldBaseline != "" && oldBaseline != newGoStr {
		report.ProseDocsToReview = scanProseDocsForGoVersion(root, oldBaseline)
	}
	return report, nil
}

// RunSyncChanged inspects modules with uncommitted or post-tag changes and
// prepares release metadata (including auto-extracted go.mod dependency bumps).
func RunSyncChanged(ctx context.Context, opts SyncChangedOptions) (Report, error) {
	if err := normalizeCommonOptions(&opts.CommonOptions); err != nil {
		return Report{}, err
	}
	if strings.TrimSpace(opts.Scope) == "" {
		opts.Scope = "services"
	}
	scopeKinds, err := parseScopeKinds(opts.Scope)
	if err != nil {
		return Report{}, err
	}

	ws, err := discoverWorkspace(ctx, opts.RootDir, opts.RepoURL, opts.Runner)
	if err != nil {
		return Report{}, err
	}
	if !ws.GitAvailable {
		return Report{}, errors.New("sync-changed requires a Git repository with release tags")
	}

	report := Report{
		Mode:    "sync-changed",
		DryRun:  opts.DryRun,
		Date:    opts.Date,
		Changes: []ModuleChange{},
	}

	var specs []moduleUpdateSpec
	for _, m := range ws.Modules {
		if !scopeKinds[m.Kind] {
			continue
		}
		if m.CurrentTagExists && !m.ChangedSinceTag && !opts.ForceBump {
			continue
		}
		if !m.CurrentTagExists && !opts.IncludeUntagged && !opts.ForceBump {
			continue
		}

		var bullets []string
		if m.CurrentTagExists {
			diffBytes, dErr := opts.Runner.Run(ctx, ws.RootDir, nil, "git", "diff", m.CurrentTag, "--", path.Join(m.Path, "go.mod"))
			if dErr == nil {
				bullets = append(bullets, extractGoModUpdatesFromDiff(string(diffBytes), ws.RepoURL)...)
			}
		}
		if strings.TrimSpace(opts.Note) != "" {
			bullets = append(bullets, cleanIssueNoteSuffix(opts.Note, opts.IssueRef))
		}
		if len(bullets) == 0 {
			if m.CurrentTagExists {
				bullets = append(bullets, cleanIssueNoteSuffix(fmt.Sprintf("Prepared release updates following `%s`.", m.CurrentTag), opts.IssueRef))
			} else {
				bullets = append(bullets, cleanIssueNoteSuffix(fmt.Sprintf("Prepared release metadata for `v%s`.", determineNextVersion(m, opts.Bump, opts.ForceBump)), opts.IssueRef))
			}
		}

		nextVer := determineNextVersion(m, opts.Bump, opts.ForceBump)
		specs = append(specs, moduleUpdateSpec{
			Module:        m,
			NextVersion:   nextVer,
			BumpMetadata:  true,
			UpdateDocker:  m.HasDockerfile,
			ChangelogNote: bullets,
		})
	}

	changes, err := executeModuleUpdates(ctx, ws, specs, opts.CommonOptions, nil)
	if err != nil {
		return report, err
	}
	report.Changes = changes
	return report, nil
}

// RunBump prepares VERSION, README.md, CHANGELOG.md, and Dockerfile updates for
// an explicit list of modules.
func RunBump(ctx context.Context, opts BumpOptions) (Report, error) {
	if err := normalizeCommonOptions(&opts.CommonOptions); err != nil {
		return Report{}, err
	}
	if len(opts.Modules) == 0 {
		return Report{}, errors.New("at least one module must be specified via --module")
	}

	ws, err := discoverWorkspace(ctx, opts.RootDir, opts.RepoURL, opts.Runner)
	if err != nil {
		return Report{}, err
	}

	report := Report{
		Mode:    "bump",
		DryRun:  opts.DryRun,
		Date:    opts.Date,
		Changes: []ModuleChange{},
	}

	seen := make(map[string]bool)
	var specs []moduleUpdateSpec
	for _, raw := range opts.Modules {
		for token := range strings.SplitSeq(raw, ",") {
			name := resolveRelativePath(strings.TrimSpace(token))
			if name == "" || name == "." {
				continue
			}
			mod, ok := findModuleByName(ws, name)
			if !ok {
				return Report{}, fmt.Errorf("module %q not found under libs/, services/, or tools/", name)
			}
			if seen[mod.Path] {
				continue
			}
			seen[mod.Path] = true

			nextVer := determineNextVersion(mod, opts.Bump, opts.ForceBump)
			var bullets []string
			if strings.TrimSpace(opts.Note) != "" {
				bullets = append(bullets, cleanIssueNoteSuffix(opts.Note, opts.IssueRef))
			} else {
				bullets = append(bullets, cleanIssueNoteSuffix(fmt.Sprintf("Prepared release `v%s`.", nextVer), opts.IssueRef))
			}

			specs = append(specs, moduleUpdateSpec{
				Module:        mod,
				NextVersion:   nextVer,
				BumpMetadata:  true,
				UpdateDocker:  mod.HasDockerfile,
				ChangelogNote: bullets,
			})
		}
	}

	changes, err := executeModuleUpdates(ctx, ws, specs, opts.CommonOptions, nil)
	if err != nil {
		return report, err
	}
	report.Changes = changes
	return report, nil
}

// RunVerify audits every discovered module for valid VERSION, clean go.mod pins,
// synchronized README.md, Keep a Changelog CHANGELOG.md entries, and Linux-only
// Dockerfiles.
func RunVerify(ctx context.Context, opts VerifyOptions) (verifyReport VerifyReport, err error) {
	if strings.TrimSpace(opts.RootDir) == "" {
		opts.RootDir = "."
	}
	ws, err := discoverWorkspace(ctx, opts.RootDir, opts.RepoURL, opts.Runner)
	if err != nil {
		return VerifyReport{}, err
	}

	root, err := os.OpenRoot(ws.RootDir)
	if err != nil {
		return VerifyReport{}, fmt.Errorf("open workspace root %s: %w", ws.RootDir, err)
	}
	defer func() {
		if closeErr := root.Close(); closeErr != nil {
			err = errors.Join(err, fmt.Errorf("close workspace root %s: %w", ws.RootDir, closeErr))
		}
	}()

	var issues []VerifyIssue
	addIssue := func(modPath, file, severity, msg string) {
		if severity == "warning" && opts.Strict {
			severity = "error"
		}
		issues = append(issues, VerifyIssue{
			Module:   modPath,
			File:     file,
			Severity: severity,
			Message:  msg,
		})
	}

	for _, m := range ws.Modules {
		verFile := path.Join(m.Path, "VERSION")
		if m.CurrentVersion == (SemVer{}) {
			addIssue(m.Path, verFile, "error", "missing or invalid single-line SemVer VERSION file")
		}
		if m.HasReplace {
			addIssue(m.Path, path.Join(m.Path, "go.mod"), "error", "go.mod must not contain local replace directives")
		}
		if m.HasPseudoInternal {
			addIssue(m.Path, path.Join(m.Path, "go.mod"), "error", "go.mod must pin tagged SemVer libs/* releases, never commit pseudo-versions")
		}

		readmeFile := path.Join(m.Path, "README.md")
		readmeBytes, rErr := root.ReadFile(readmeFile)
		if rErr != nil || len(strings.TrimSpace(string(readmeBytes))) == 0 {
			addIssue(m.Path, readmeFile, "error", "missing or empty README.md")
		} else {
			ri := inspectREADME(string(readmeBytes))
			if !ri.HasVersionLine {
				addIssue(m.Path, readmeFile, "warning", "README.md does not contain a recognized version header line")
			} else if m.CurrentVersion != (SemVer{}) && ri.FoundVersion != m.CurrentVersion.String() {
				addIssue(m.Path, readmeFile, "error", fmt.Sprintf("README.md reports version %s while VERSION contains %s", ri.FoundVersion, m.CurrentVersion))
			}
			if ri.HasGoBaseline && m.GoVersion != "" && ri.FoundGoBaseline != m.GoVersion {
				addIssue(m.Path, readmeFile, "warning", fmt.Sprintf("README.md Go Baseline %s differs from go.mod %s", ri.FoundGoBaseline, m.GoVersion))
			}
		}

		changelogFile := path.Join(m.Path, "CHANGELOG.md")
		clBytes, clErr := root.ReadFile(changelogFile)
		if clErr != nil || len(strings.TrimSpace(string(clBytes))) == 0 {
			addIssue(m.Path, changelogFile, "error", "missing or empty CHANGELOG.md")
		} else if m.CurrentVersion != (SemVer{}) {
			ci := inspectCHANGELOG(string(clBytes), m.CurrentVersion)
			if !ci.HasUnreleased {
				addIssue(m.Path, changelogFile, "warning", "CHANGELOG.md is missing '## [Unreleased]' section")
			}
			if !ci.HasVersionEntry || ci.VersionDate == "" {
				if !opts.AllowUnreleased || !ci.HasUnreleased {
					addIssue(m.Path, changelogFile, "error", fmt.Sprintf("CHANGELOG.md is missing dated section '## [%s] - YYYY-MM-DD'", m.CurrentVersion))
				}
			}
			wantUnreleased := fmt.Sprintf("%s/compare/%sv%s...HEAD", ws.RepoURL, m.TagPrefix, m.CurrentVersion)
			if ci.UnreleasedLink == "" {
				addIssue(m.Path, changelogFile, "warning", fmt.Sprintf("CHANGELOG.md is missing '[Unreleased]: %s' reference link", wantUnreleased))
			} else if ci.UnreleasedLink != wantUnreleased {
				addIssue(m.Path, changelogFile, "warning", fmt.Sprintf("CHANGELOG.md [Unreleased] link points to %s (expected %s)", ci.UnreleasedLink, wantUnreleased))
			}
			if ci.VersionLink == "" {
				addIssue(m.Path, changelogFile, "warning", fmt.Sprintf("CHANGELOG.md is missing '[%s]: ...' reference link", m.CurrentVersion))
			}
		}

		if m.Kind == KindService {
			dfFile := path.Join(m.Path, "Dockerfile")
			dfBytes, dfErr := root.ReadFile(dfFile)
			if dfErr != nil {
				addIssue(m.Path, dfFile, "error", "missing service Dockerfile")
			} else {
				dfStr := string(dfBytes)
				if !strings.Contains(dfStr, "distroless/static") {
					addIssue(m.Path, dfFile, "error", "Dockerfile must target gcr.io/distroless/static runtime (ADR-0023)")
				}
				if m.DockerGoVersion != "" && m.GoVersion != "" && m.DockerGoVersion != m.GoVersion {
					addIssue(m.Path, dfFile, "error", fmt.Sprintf("Dockerfile builder golang:%s differs from go.mod %s", m.DockerGoVersion, m.GoVersion))
				}
				if m.DockerServiceVer != "" && m.CurrentVersion != (SemVer{}) && m.DockerServiceVer != m.CurrentVersion.String() {
					addIssue(m.Path, dfFile, "warning", fmt.Sprintf("Dockerfile ARG SERVICE_VERSION=%s differs from VERSION %s", m.DockerServiceVer, m.CurrentVersion))
				}
			}
		}
	}

	passed := true
	for _, iss := range issues {
		if iss.Severity == "error" {
			passed = false
			break
		}
	}

	return VerifyReport{
		Passed:         passed,
		ModulesChecked: len(ws.Modules),
		Issues:         issues,
	}, nil
}

// RunTagPlan returns topological release tags for modules in scope.
func RunTagPlan(ctx context.Context, opts TagPlanOptions) (TagPlanReport, error) {
	if strings.TrimSpace(opts.RootDir) == "" {
		opts.RootDir = "."
	}
	if strings.TrimSpace(opts.Scope) == "" {
		opts.Scope = "all"
	}
	scopeKinds, err := parseScopeKinds(opts.Scope)
	if err != nil {
		return TagPlanReport{}, err
	}

	ws, err := discoverWorkspace(ctx, opts.RootDir, "", opts.Runner)
	if err != nil {
		return TagPlanReport{}, err
	}

	entries := make([]TagEntry, 0)
	for _, m := range ws.Modules {
		if !scopeKinds[m.Kind] {
			continue
		}
		if m.CurrentVersion == (SemVer{}) {
			continue
		}
		if m.CurrentTagExists && !opts.IncludeTagged {
			continue
		}
		entries = append(entries, TagEntry{
			Module:        m.Path,
			Kind:          m.Kind,
			Layer:         m.Layer,
			Version:       m.CurrentVersion.String(),
			Tag:           m.CurrentTag,
			AlreadyTagged: m.CurrentTagExists,
		})
	}
	return TagPlanReport{Entries: entries}, nil
}

// WritePlan outputs plan in human-readable text or JSON format.
func WritePlan(w io.Writer, plan WorkspacePlan, format string) error {
	if strings.EqualFold(strings.TrimSpace(format), "json") {
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		return enc.Encode(plan)
	}

	if _, err := fmt.Fprintf(w, "%-32s %-7s %-5s %-10s %-8s %-20s %s\n",
		"MODULE", "KIND", "LAYER", "VERSION", "GO", "STATUS", "OUTDATED_LIBS"); err != nil {
		return err
	}
	if _, err := fmt.Fprintf(w, "%-32s %-7s %-5s %-10s %-8s %-20s %s\n",
		"------", "----", "-----", "-------", "--", "------", "-------------"); err != nil {
		return err
	}
	for _, m := range plan.Modules {
		outdated := "-"
		if len(m.OutdatedLibs) > 0 {
			outdated = strings.Join(m.OutdatedLibs, ", ")
		}
		if _, err := fmt.Fprintf(w, "%-32s %-7s %-5d %-10s %-8s %-20s %s\n",
			m.Path, m.Kind, m.Layer, m.Version, m.GoVersion, m.Status, outdated); err != nil {
			return err
		}
	}
	return nil
}

// WriteReport outputs report in human-readable text, markdown summary, or JSON format.
func WriteReport(w io.Writer, report Report, format string) error {
	switch strings.ToLower(strings.TrimSpace(format)) {
	case "json":
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		return enc.Encode(report)
	case "markdown":
		return writeMarkdownReport(w, report)
	default:
		return writeTextReport(w, report)
	}
}

// WriteVerifyReport outputs verifyReport in text or JSON format.
func WriteVerifyReport(w io.Writer, verifyReport VerifyReport, format string) error {
	if strings.EqualFold(strings.TrimSpace(format), "json") {
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		return enc.Encode(verifyReport)
	}

	for _, iss := range verifyReport.Issues {
		if _, err := fmt.Fprintf(w, "[%s] %s (%s): %s\n", strings.ToUpper(iss.Severity), iss.Module, iss.File, iss.Message); err != nil {
			return err
		}
	}
	status := "OK"
	if !verifyReport.Passed {
		status = "FAILED"
	}
	_, err := fmt.Fprintf(w, "==> [release-verify] %s (%d modules checked, %d issues)\n", status, verifyReport.ModulesChecked, len(verifyReport.Issues))
	return err
}

// WriteTagPlanReport outputs tagReport in commands, tags, or JSON format.
func WriteTagPlanReport(w io.Writer, tagReport TagPlanReport, format string) error {
	switch strings.ToLower(strings.TrimSpace(format)) {
	case "json":
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		return enc.Encode(tagReport)
	case "tags":
		for _, e := range tagReport.Entries {
			if _, err := fmt.Fprintln(w, e.Tag); err != nil {
				return err
			}
		}
		return nil
	default:
		if len(tagReport.Entries) == 0 {
			_, err := fmt.Fprintln(w, "No untagged module versions pending release.")
			return err
		}
		if _, err := fmt.Fprintln(w, "# Topological release tags ready after merging/pushing to origin/main:"); err != nil {
			return err
		}
		for _, e := range tagReport.Entries {
			state := ""
			if e.AlreadyTagged {
				state = " # already tagged"
			}
			var cmd string
			if e.Kind == KindService {
				svc := strings.TrimPrefix(e.Module, "services/")
				cmd = fmt.Sprintf("make tag SERVICE=%s", svc)
			} else {
				cmd = fmt.Sprintf("make tag MODULE=%s", e.Module)
			}
			if _, err := fmt.Fprintf(w, "%-42s # %s%s\n", cmd, e.Tag, state); err != nil {
				return err
			}
		}
		if _, err := fmt.Fprintln(w, "\n# Or batch-tag and push 1-by-1 (safe for GitHub's 3-tag push limit):"); err != nil {
			return err
		}
		_, err := fmt.Fprintln(w, "make tag-missing && make tag-push")
		return err
	}
}

func writeTextReport(w io.Writer, report Report) error {
	modeLabel := report.Mode
	if report.DryRun {
		modeLabel += " (dry-run)"
	}
	if _, err := fmt.Fprintf(w, "==> [%s] date=%s modules=%d\n", modeLabel, report.Date, len(report.Changes)); err != nil {
		return err
	}
	for _, c := range report.Changes {
		verTransition := fmt.Sprintf("%s -> %s", c.OldVersion, c.NewVersion)
		if c.Action == "baseline-only" {
			verTransition = c.OldVersion + " (baseline)"
		} else if c.OldVersion == c.NewVersion {
			verTransition = c.NewVersion + " (unreleased)"
		}
		if _, err := fmt.Fprintf(w, "  - %-30s [%-18s] %s (%s)\n", c.Path, c.Action, verTransition, c.ReleaseTag); err != nil {
			return err
		}
		for _, b := range c.Bullets {
			if _, err := fmt.Fprintf(w, "      * %s\n", b); err != nil {
				return err
			}
		}
	}
	if len(report.RepoFiles) > 0 {
		if _, err := fmt.Fprintf(w, "Repository baseline files: %s\n", strings.Join(report.RepoFiles, ", ")); err != nil {
			return err
		}
	}
	if len(report.ProseDocsToReview) > 0 {
		if _, err := fmt.Fprintf(w, "Docs still referencing outgoing Go version (review per docs/GO_UPGRADE_CHECKLIST.md §3.7):\n"); err != nil {
			return err
		}
		for _, p := range report.ProseDocsToReview {
			if _, err := fmt.Fprintf(w, "  - %s\n", p); err != nil {
				return err
			}
		}
	}
	for _, warn := range report.Warnings {
		if _, err := fmt.Fprintf(w, "Warning: %s\n", warn); err != nil {
			return err
		}
	}
	return nil
}

func writeMarkdownReport(w io.Writer, report Report) error {
	title := fmt.Sprintf("### Release Preparation Summary (`%s`", report.Mode)
	if report.DryRun {
		title += ", dry-run"
	}
	title += ")"
	if _, err := fmt.Fprintln(w, title); err != nil {
		return err
	}
	if _, err := fmt.Fprintf(w, "\n- **Release Date:** `%s`\n- **Modules Updated:** `%d`\n\n", report.Date, len(report.Changes)); err != nil {
		return err
	}
	if len(report.Changes) > 0 {
		if _, err := fmt.Fprintln(w, "| Module | Action | Version | Release Tag |"); err != nil {
			return err
		}
		if _, err := fmt.Fprintln(w, "| :--- | :--- | :--- | :--- |"); err != nil {
			return err
		}
		for _, c := range report.Changes {
			verCell := fmt.Sprintf("`%s` -> `%s`", c.OldVersion, c.NewVersion)
			if c.Action == "baseline-only" {
				verCell = fmt.Sprintf("`%s` (baseline)", c.OldVersion)
			} else if c.OldVersion == c.NewVersion {
				verCell = fmt.Sprintf("`%s` (unreleased)", c.NewVersion)
			}
			if _, err := fmt.Fprintf(w, "| `%s` | `%s` | %s | `%s` |\n", c.Path, c.Action, verCell, c.ReleaseTag); err != nil {
				return err
			}
		}
	}
	if len(report.RepoFiles) > 0 {
		if _, err := fmt.Fprintf(w, "\n- **Repository Baseline Files:** `%s`\n", strings.Join(report.RepoFiles, "`, `")); err != nil {
			return err
		}
	}
	if len(report.ProseDocsToReview) > 0 {
		if _, err := fmt.Fprintf(w, "- **Prose Docs to Review (`GO_UPGRADE_CHECKLIST.md` §3.7):** `%s`\n", strings.Join(report.ProseDocsToReview, "`, `")); err != nil {
			return err
		}
	}
	if len(report.Warnings) > 0 {
		if _, err := fmt.Fprintln(w, "\n#### Advisories"); err != nil {
			return err
		}
		for _, warn := range report.Warnings {
			if _, err := fmt.Fprintf(w, "- %s\n", warn); err != nil {
				return err
			}
		}
	}
	hasTaggedReleases := false
	for _, c := range report.Changes {
		if c.Action != "baseline-only" {
			hasTaggedReleases = true
			break
		}
	}
	if hasTaggedReleases {
		if _, err := fmt.Fprintln(w, "\n#### Next Steps After Push / Merge\n\n```bash\ngit checkout main && git pull --ff-only origin main\nmake tag-missing\nmake tag-push\n```"); err != nil {
			return err
		}
	}
	return nil
}

func resolveLibTargets(ws *Workspace, rawLibs []string, allLibs bool) ([]libTarget, error) {
	if allLibs {
		var out []libTarget
		for _, m := range ws.Modules {
			if m.Kind != KindLib {
				continue
			}
			if m.CurrentVersion == (SemVer{}) {
				return nil, fmt.Errorf("%s/VERSION is missing or invalid", m.Path)
			}
			out = append(out, libTarget{Mod: m, TargetVer: m.CurrentVersion})
		}
		if len(out) == 0 {
			return nil, errors.New("no libs/* modules discovered in workspace")
		}
		return out, nil
	}

	if len(rawLibs) == 0 {
		return nil, errors.New("specify at least one --lib (or pass --all-libs)")
	}

	var out []libTarget
	seen := make(map[string]bool)
	for _, entry := range rawLibs {
		for token := range strings.SplitSeq(entry, ",") {
			trimmed := strings.TrimSpace(token)
			if trimmed == "" {
				continue
			}
			libSpec, verSpec, hasAt := strings.Cut(trimmed, "@")
			libPath := resolveRelativePath(libSpec)
			if !strings.HasPrefix(libPath, "libs/") {
				libPath = "libs/" + libPath
			}
			idx, ok := ws.byPath[libPath]
			if !ok || ws.Modules[idx].Kind != KindLib {
				return nil, fmt.Errorf("shared library %q not found under libs/", libPath)
			}
			libMod := ws.Modules[idx]
			targetVer := libMod.CurrentVersion
			if hasAt {
				sv, pErr := ParseSemVer(strings.TrimPrefix(strings.TrimSpace(verSpec), "v"))
				if pErr != nil {
					return nil, fmt.Errorf("invalid version in --lib %q: %w", trimmed, pErr)
				}
				targetVer = sv
			} else if targetVer == (SemVer{}) {
				return nil, fmt.Errorf("%s/VERSION is missing or invalid", libMod.Path)
			}
			if seen[libMod.Path] {
				continue
			}
			seen[libMod.Path] = true
			out = append(out, libTarget{Mod: libMod, TargetVer: targetVer})
		}
	}
	if len(out) == 0 {
		return nil, errors.New("no valid --lib targets resolved")
	}
	return out, nil
}

func findModuleByName(ws *Workspace, name string) (Module, bool) {
	if idx, ok := ws.byPath[name]; ok {
		return ws.Modules[idx], true
	}
	if !strings.Contains(name, "/") {
		for _, prefix := range []string{"services/", "libs/", "tools/"} {
			if idx, ok := ws.byPath[prefix+name]; ok {
				return ws.Modules[idx], true
			}
		}
	}
	return Module{}, false
}

func determineNextVersion(m Module, bump BumpLevel, forceBump bool) SemVer {
	if m.CurrentVersion == (SemVer{}) {
		return SemVer{Major: 0, Minor: 1, Patch: 0}
	}
	if m.CurrentTagExists || forceBump {
		return m.CurrentVersion.Bump(bump)
	}
	return m.CurrentVersion
}

func pinnedVersionAtTag(ctx context.Context, rootDir string, m Module, libImport string, runner CommandRunner) string {
	out, err := runner.Run(ctx, rootDir, nil, "git", "show", m.CurrentTag+":"+path.Join(m.Path, "go.mod"))
	if err != nil {
		return ""
	}
	for line := range strings.SplitSeq(string(out), "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 2 && fields[0] == libImport {
			return fields[1]
		}
	}
	return ""
}

func dominantGoVersion(ws *Workspace) string {
	counts := make(map[string]int)
	bestVer := ""
	bestCount := 0
	for _, m := range ws.Modules {
		if m.GoVersion == "" {
			continue
		}
		counts[m.GoVersion]++
		if counts[m.GoVersion] > bestCount || (counts[m.GoVersion] == bestCount && m.GoVersion > bestVer) {
			bestCount = counts[m.GoVersion]
			bestVer = m.GoVersion
		}
	}
	return bestVer
}

func previewRepoGoFiles(root *os.Root, newGo SemVer) []string {
	var preview []string
	newGoStr := newGo.String()
	newMinorStr := fmt.Sprintf("%d.%d", newGo.Major, newGo.Minor)

	for _, rel := range []string{
		".github/workflows/ci.yml",
		".github/workflows/release-service.yml",
		".github/workflows/security.yml",
		".github/workflows/prepare-release.yml",
	} {
		data, err := root.ReadFile(rel)
		if err != nil {
			continue
		}
		_, changed := transformLines(string(data), func(line string) string {
			if m := workflowGoVerRe.FindStringSubmatch(line); len(m) == 4 {
				return m[1] + newGoStr + m[3]
			}
			if m := workflowHeaderGoRe.FindStringSubmatch(line); len(m) == 4 {
				return m[1] + newGoStr + m[3]
			}
			return line
		})
		if changed {
			preview = append(preview, rel)
		}
	}

	for _, rel := range []string{"docs/templates/lib-README.md", "docs/templates/service-README.md"} {
		data, err := root.ReadFile(rel)
		if err != nil {
			continue
		}
		if _, changed, _, _, uErr := updateREADME(string(data), "", newGoStr, false, true); uErr == nil && changed {
			preview = append(preview, rel)
		}
	}

	if data, err := root.ReadFile("qodana.yaml"); err == nil {
		if _, changed := transformLines(string(data), func(line string) string {
			if m := qodanaHeaderGoRe.FindStringSubmatch(line); len(m) == 4 {
				return m[1] + newGoStr + m[3]
			}
			return line
		}); changed {
			preview = append(preview, "qodana.yaml")
		}
	}

	if data, err := root.ReadFile(".golangci.yml"); err == nil {
		if _, changed := transformLines(string(data), func(line string) string {
			if m := golangciHeaderGoRe.FindStringSubmatch(line); len(m) == 4 {
				return m[1] + newMinorStr + m[3]
			}
			return line
		}); changed {
			preview = append(preview, ".golangci.yml")
		}
	}

	return preview
}

func executeModuleUpdates(
	ctx context.Context,
	ws *Workspace,
	specs []moduleUpdateSpec,
	common CommonOptions,
	extraGoEnv []string,
) (results []ModuleChange, err error) {
	if len(specs) == 0 {
		return []ModuleChange{}, nil
	}

	results = make([]ModuleChange, len(specs))
	if common.DryRun {
		for i, sp := range specs {
			action := "baseline-only"
			if sp.BumpMetadata {
				if sp.NextVersion.Compare(sp.Module.CurrentVersion) > 0 {
					action = "bumped"
				} else {
					action = "updated-unreleased"
				}
			}
			results[i] = ModuleChange{
				Path:       sp.Module.Path,
				Kind:       sp.Module.Kind,
				Layer:      sp.Module.Layer,
				Action:     action,
				OldVersion: sp.Module.CurrentVersion.String(),
				NewVersion: sp.NextVersion.String(),
				ReleaseTag: sp.Module.TagPrefix + sp.NextVersion.Tag(),
				Bullets:    sp.ChangelogNote,
			}
		}
		return results, nil
	}

	root, err := os.OpenRoot(ws.RootDir)
	if err != nil {
		return nil, fmt.Errorf("open workspace root %s: %w", ws.RootDir, err)
	}
	defer func() {
		if closeErr := root.Close(); closeErr != nil {
			err = errors.Join(err, fmt.Errorf("close workspace root %s: %w", ws.RootDir, closeErr))
		}
	}()

	skipTidy := slices.Contains(extraGoEnv, "RELEASEPREP_SKIP_TIDY=1")
	filteredEnv := []string{"GOWORK=off"}
	for _, kv := range extraGoEnv {
		if kv != "RELEASEPREP_SKIP_TIDY=1" {
			filteredEnv = append(filteredEnv, kv)
		}
	}

	sem := make(chan struct{}, common.Jobs)
	var wg sync.WaitGroup
	errs := make([]error, len(specs))

	for i, sp := range specs {
		wg.Add(1)
		go func(idx int, spec moduleUpdateSpec) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				errs[idx] = ctx.Err()
				return
			}

			change, uErr := applySingleModuleUpdate(ctx, root, ws, spec, common, filteredEnv, skipTidy)
			if uErr != nil {
				errs[idx] = fmt.Errorf("%s: %w", spec.Module.Path, uErr)
				return
			}
			results[idx] = change
		}(i, sp)
	}
	wg.Wait()

	var joined []error
	for _, e := range errs {
		if e != nil {
			joined = append(joined, e)
		}
	}
	if len(joined) > 0 {
		return results, errors.Join(joined...)
	}
	return results, nil
}

func applySingleModuleUpdate(
	ctx context.Context,
	root *os.Root,
	ws *Workspace,
	spec moduleUpdateSpec,
	common CommonOptions,
	goEnv []string,
	skipTidy bool,
) (ModuleChange, error) {
	m := spec.Module
	modAbsDir := filepath.Join(ws.RootDir, filepath.FromSlash(m.Path))
	var modified []string

	if spec.UpdateGoMod {
		if len(spec.GoGetTargets) > 0 {
			args := append([]string{"get"}, spec.GoGetTargets...)
			if _, err := common.Runner.Run(ctx, modAbsDir, goEnv, "go", args...); err != nil {
				return ModuleChange{}, fmt.Errorf("%w (ensure libs/* release tag(s) are published to origin/proxy via 'make tag MODULE=libs/<name> && make tag-push MODULE=libs/<name>', or pass --skip-go-get)", err)
			}
			if !skipTidy {
				if _, err := common.Runner.Run(ctx, modAbsDir, goEnv, "go", "mod", "tidy"); err != nil {
					return ModuleChange{}, err
				}
			}
			modified = append(modified, path.Join(m.Path, "go.mod"), path.Join(m.Path, "go.sum"))
		} else if spec.SetGoVersion != "" {
			editArgs := []string{"mod", "edit", "-go=" + spec.SetGoVersion}
			if spec.SetToolchain != "" {
				editArgs = append(editArgs, "-toolchain="+spec.SetToolchain)
			}
			editEnv := append(slices.Clone(goEnv), "GOTOOLCHAIN=local")
			if _, err := common.Runner.Run(ctx, modAbsDir, editEnv, "go", editArgs...); err != nil {
				return ModuleChange{}, err
			}
			if !skipTidy {
				if _, err := common.Runner.Run(ctx, modAbsDir, goEnv, "go", "mod", "tidy"); err != nil {
					return ModuleChange{}, err
				}
			}
			modified = append(modified, path.Join(m.Path, "go.mod"))
		}
	}

	if spec.BumpMetadata {
		verRel := path.Join(m.Path, "VERSION")
		verWant := spec.NextVersion.String() + "\n"
		existingVerBytes, readErr := root.ReadFile(verRel)
		if readErr != nil && !errors.Is(readErr, os.ErrNotExist) {
			return ModuleChange{}, fmt.Errorf("read %s: %w", verRel, readErr)
		}
		if string(existingVerBytes) != verWant {
			if err := writeAtomicRootFile(root, verRel, []byte(verWant), 0o644); err != nil {
				return ModuleChange{}, err
			}
			modified = append(modified, verRel)
		}
	}

	if spec.BumpMetadata || spec.UpdateGoBase {
		readmeRel := path.Join(m.Path, "README.md")
		readmeBytes, err := root.ReadFile(readmeRel)
		if err != nil {
			return ModuleChange{}, fmt.Errorf("read %s: %w", readmeRel, err)
		}
		nextReadme, changed, _, _, err := updateREADME(
			string(readmeBytes),
			spec.NextVersion.String(),
			spec.SetGoVersion,
			spec.BumpMetadata,
			spec.UpdateGoBase,
		)
		if err != nil {
			return ModuleChange{}, fmt.Errorf("update %s: %w", readmeRel, err)
		}
		if changed {
			if err := writeAtomicRootFile(root, readmeRel, []byte(nextReadme), 0o644); err != nil {
				return ModuleChange{}, err
			}
			modified = append(modified, readmeRel)
		}
	}

	if spec.BumpMetadata {
		clRel := path.Join(m.Path, "CHANGELOG.md")
		clBytes, err := root.ReadFile(clRel)
		if err != nil {
			return ModuleChange{}, fmt.Errorf("read %s: %w", clRel, err)
		}
		nextCL, changed, err := updateCHANGELOG(
			string(clBytes),
			m.TagPrefix,
			ws.RepoURL,
			spec.NextVersion,
			common.Date,
			common.Section,
			spec.ChangelogNote,
		)
		if err != nil {
			return ModuleChange{}, fmt.Errorf("update %s: %w", clRel, err)
		}
		if changed {
			if err := writeAtomicRootFile(root, clRel, []byte(nextCL), 0o644); err != nil {
				return ModuleChange{}, err
			}
			modified = append(modified, clRel)
		}
	}

	if spec.UpdateDocker && m.HasDockerfile {
		dfRel := path.Join(m.Path, "Dockerfile")
		dfBytes, err := root.ReadFile(dfRel)
		if err != nil {
			return ModuleChange{}, fmt.Errorf("read %s: %w", dfRel, err)
		}
		nextDF, changed := updateDockerfile(
			string(dfBytes),
			spec.SetGoVersion,
			spec.SetDistro,
			spec.NextVersion.String(),
			spec.SetGoVersion != "",
			spec.BumpMetadata,
		)
		if changed {
			if err := writeAtomicRootFile(root, dfRel, []byte(nextDF), 0o644); err != nil {
				return ModuleChange{}, err
			}
			modified = append(modified, dfRel)
		}
	}

	action := "baseline-only"
	if spec.BumpMetadata {
		if spec.NextVersion.Compare(m.CurrentVersion) > 0 {
			action = "bumped"
		} else {
			action = "updated-unreleased"
		}
	}

	return ModuleChange{
		Path:          m.Path,
		Kind:          m.Kind,
		Layer:         m.Layer,
		Action:        action,
		OldVersion:    m.CurrentVersion.String(),
		NewVersion:    spec.NextVersion.String(),
		ReleaseTag:    m.TagPrefix + spec.NextVersion.Tag(),
		Bullets:       spec.ChangelogNote,
		FilesModified: modified,
	}, nil
}
