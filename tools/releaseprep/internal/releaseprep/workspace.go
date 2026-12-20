// SPDX-License-Identifier: BSD-3-Clause

package releaseprep

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

const (
	// DefaultRepoURL is the canonical GitHub repository base URL used when generating
	// Keep a Changelog comparison and tag reference links.
	DefaultRepoURL = "https://github.com/ladrost/princesspink"

	// Internal module path prefix shared by all PrincessPink Go modules.
	internalModulePrefix = "github.com/ladrost/princesspink/"

	// Internal module import prefix shared by all libs/* shared libraries.
	internalLibPrefix = internalModulePrefix + "libs/"
)

// ModuleKind classifies a standalone Go module inside the PrincessPink workspace.
type ModuleKind string

const (
	// KindLib identifies shared libraries under libs/*.
	KindLib ModuleKind = "lib"

	// KindTool identifies standalone developer CLI tools under tools/*.
	KindTool ModuleKind = "tool"

	// KindService identifies independently versioned microservices under services/*.
	KindService ModuleKind = "service"
)

// ModRequire describes a dependency entry parsed from go.mod via `go mod edit -json`.
type ModRequire struct {
	// Path is the Go module import path.
	Path string `json:"path"`

	// Version is the pinned semantic version or pseudo-version (with leading "v").
	Version string `json:"version"`

	// Indirect reports whether go.mod marks this requirement with `// indirect`.
	Indirect bool `json:"indirect"`

	// IsInternalLib reports whether Path lies under the shared libs/* prefix.
	IsInternalLib bool `json:"is_internal_lib"`
}

// Module holds discovered manifest, Git tag, Dockerfile, and dependency-layer
// metadata for a single standalone Go module.
type Module struct {
	// Path is the workspace-relative directory (for example, "services/user-admin").
	Path string `json:"path"`

	// Name is the leaf directory name (for example, "user-admin").
	Name string `json:"name"`

	// ImportPath is the declared module path from go.mod.
	ImportPath string `json:"import_path"`

	// Kind classifies the module as lib, tool, or service.
	Kind ModuleKind `json:"kind"`

	// GoVersion is the `go` directive from go.mod (for example, "1.27.5").
	GoVersion string `json:"go_version"`

	// Toolchain is the optional `toolchain` directive from go.mod, if present.
	Toolchain string `json:"toolchain,omitempty"`

	// CurrentVersion is the parsed single-line SemVer from VERSION.
	CurrentVersion SemVer `json:"current_version"`

	// TagPrefix is the immutable Git tag prefix ("libs/<name>/", "tools/<name>/", or "<service>/").
	TagPrefix string `json:"tag_prefix"`

	// CurrentTag is the expected Git tag for CurrentVersion.
	CurrentTag string `json:"current_tag"`

	// CurrentTagExists reports whether CurrentTag resolves in the local Git repository.
	CurrentTagExists bool `json:"current_tag_exists"`

	// ChangedSinceTag reports whether files inside Path differ from CurrentTag or are dirty.
	ChangedSinceTag bool `json:"changed_since_tag"`

	// Requires lists all module requirements declared in go.mod.
	Requires []ModRequire `json:"requires,omitempty"`

	// HasReplace reports whether go.mod contains any `replace` directives.
	HasReplace bool `json:"has_replace"`

	// HasPseudoInternal reports whether go.mod pins an internal libs/* commit pseudo-version.
	HasPseudoInternal bool `json:"has_pseudo_internal"`

	// HasDockerfile reports whether services/<name>/Dockerfile exists.
	HasDockerfile bool `json:"has_dockerfile"`

	// DockerGoVersion is the golang builder image Go version in Dockerfile, if found.
	DockerGoVersion string `json:"docker_go_version,omitempty"`

	// DockerDistro is the Debian image tag suffix in Dockerfile (for example, "trixie"), if found.
	DockerDistro string `json:"docker_distro,omitempty"`

	// DockerServiceVer is the default ARG SERVICE_VERSION value in Dockerfile, if found.
	DockerServiceVer string `json:"docker_service_ver,omitempty"`

	// Layer is the topological dependency wave (0+ for libs/*; maxLibLayer+1 for tools/services).
	Layer int `json:"layer"`
}

// Workspace captures the discovered multi-module layout, Git availability, and
// acyclic libs/* dependency graph rooted at RootDir.
type Workspace struct {
	// RootDir is the cleaned filesystem path to the repository root.
	RootDir string `json:"root_dir"`

	// RepoURL is the normalized GitHub repository URL without a trailing slash.
	RepoURL string `json:"repo_url"`

	// GitAvailable reports whether RootDir is inside a Git work tree.
	GitAvailable bool `json:"git_available"`

	// Modules holds all discovered modules sorted by topological layer then path.
	Modules []Module `json:"modules"`

	byPath   map[string]int
	byImport map[string]int
}

type goModJSON struct {
	Module struct {
		Path string `json:"Path"`
	} `json:"Module"`
	Go        string `json:"Go"`
	Toolchain string `json:"Toolchain"`
	Require   []struct {
		Path     string `json:"Path"`
		Version  string `json:"Version"`
		Indirect bool   `json:"Indirect"`
	} `json:"Require"`
	Replace []json.RawMessage `json:"Replace"`
}

var (
	pseudoVersionRe = regexp.MustCompile(`^(v0\.0\.0-|v[0-9]+\.[0-9]+\.[0-9]+(-[^\s]*)?[.-][0-9]{14}-[0-9a-f]{12}(\+incompatible)?)$`)
	dockerFromGoRe  = regexp.MustCompile(`(?i)^\s*FROM\s+(?:--platform=\S+\s+)?golang:([0-9]+\.[0-9]+(?:\.[0-9]+)?)(?:-([A-Za-z0-9._-]+))?(?:\s|$)`)
	dockerSvcVerRe  = regexp.MustCompile(`^\s*ARG\s+SERVICE_VERSION\s*=\s*([^\s#]+)`)
)

// scopeFilter parses a comma-separated target scope ("services", "tools", "libs",
// "all") into a lookup set of allowed [ModuleKind] values.
func parseScopeKinds(raw string) (map[ModuleKind]bool, error) {
	trimmed := strings.TrimSpace(strings.ToLower(raw))
	if trimmed == "" || trimmed == "services" {
		return map[ModuleKind]bool{KindService: true}, nil
	}
	if trimmed == "none" {
		return map[ModuleKind]bool{}, nil
	}
	if trimmed == "all" {
		return map[ModuleKind]bool{KindLib: true, KindTool: true, KindService: true}, nil
	}

	kinds := make(map[ModuleKind]bool)
	for token := range strings.SplitSeq(trimmed, ",") {
		switch strings.TrimSpace(token) {
		case "services", "service":
			kinds[KindService] = true
		case "tools", "tool":
			kinds[KindTool] = true
		case "libs", "lib":
			kinds[KindLib] = true
		case "all":
			kinds[KindLib] = true
			kinds[KindTool] = true
			kinds[KindService] = true
		case "":
			return nil, fmt.Errorf("empty token in scope %q", raw)
		default:
			return nil, fmt.Errorf("unknown scope %q (expected services, tools, libs, all, none, or comma-separated kinds)", raw)
		}
	}
	return kinds, nil
}

func discoverWorkspace(ctx context.Context, rootDir, repoURL string, runner CommandRunner) (ws *Workspace, err error) {
	cleanRoot, err := filepath.Abs(strings.TrimSpace(rootDir))
	if err != nil {
		return nil, fmt.Errorf("resolve workspace root %q: %w", rootDir, err)
	}
	if repoURL == "" {
		repoURL = DefaultRepoURL
	}
	repoURL = strings.TrimRight(strings.TrimSpace(repoURL), "/")

	if runner == nil {
		runner = ExecRunner{}
	}

	root, err := os.OpenRoot(cleanRoot)
	if err != nil {
		return nil, fmt.Errorf("open workspace root %s: %w", cleanRoot, err)
	}
	defer func() {
		if closeErr := root.Close(); closeErr != nil {
			err = errors.Join(err, fmt.Errorf("close workspace root %s: %w", cleanRoot, closeErr))
		}
	}()

	modPaths, err := findModuleDirs(root)
	if err != nil {
		return nil, err
	}

	gitAvailable := false
	tagSet := make(map[string]bool)
	if _, gitErr := runner.Run(ctx, cleanRoot, nil, "git", "rev-parse", "--is-inside-work-tree"); gitErr == nil {
		gitAvailable = true
		if tagsOut, tagErr := runner.Run(ctx, cleanRoot, nil, "git", "tag", "--list"); tagErr == nil {
			for line := range strings.SplitSeq(string(tagsOut), "\n") {
				t := strings.TrimSpace(line)
				if t != "" {
					tagSet[t] = true
				}
			}
		}
	}

	ws = &Workspace{
		RootDir:      cleanRoot,
		RepoURL:      repoURL,
		GitAvailable: gitAvailable,
		Modules:      make([]Module, 0, len(modPaths)),
		byPath:       make(map[string]int, len(modPaths)),
		byImport:     make(map[string]int, len(modPaths)),
	}

	for _, modPath := range modPaths {
		mod, modErr := loadModule(ctx, root, cleanRoot, modPath, tagSet, gitAvailable, runner)
		if modErr != nil {
			return nil, modErr
		}
		ws.Modules = append(ws.Modules, mod)
	}

	if layerErr := assignLayers(ws); layerErr != nil {
		return nil, layerErr
	}

	sort.Slice(ws.Modules, func(i, j int) bool {
		if ws.Modules[i].Layer != ws.Modules[j].Layer {
			return ws.Modules[i].Layer < ws.Modules[j].Layer
		}
		if ws.Modules[i].Kind != ws.Modules[j].Kind {
			return kindOrder(ws.Modules[i].Kind) < kindOrder(ws.Modules[j].Kind)
		}
		return ws.Modules[i].Path < ws.Modules[j].Path
	})

	for idx, m := range ws.Modules {
		ws.byPath[m.Path] = idx
		ws.byImport[m.ImportPath] = idx
	}

	return ws, nil
}

func kindOrder(k ModuleKind) int {
	switch k {
	case KindLib:
		return 0
	case KindTool:
		return 1
	case KindService:
		return 2
	default:
		return 3
	}
}

func findModuleDirs(root *os.Root) ([]string, error) {
	var paths []string

	// Match Makefile discovery rules:
	//   libs/* (any nested go.mod excluding libs/proto/gen),
	//   services/<name>/go.mod (depth 2), tools/<name>/go.mod (depth 2).
	if _, err := root.Stat("libs"); err == nil {
		err = fs.WalkDir(root.FS(), "libs", func(p string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if d.IsDir() && p == "libs/proto/gen" {
				return fs.SkipDir
			}
			if !d.IsDir() && path.Base(p) == "go.mod" {
				dir := path.Dir(p)
				if dir != "libs" {
					paths = append(paths, dir)
				}
			}
			return nil
		})
		if err != nil {
			return nil, fmt.Errorf("walk libs modules: %w", err)
		}
	}

	for _, top := range []string{"services", "tools"} {
		if _, err := root.Stat(top); err != nil {
			continue
		}
		entries, err := fs.ReadDir(root.FS(), top)
		if err != nil {
			return nil, fmt.Errorf("read %s directory: %w", top, err)
		}
		for _, entry := range entries {
			if !entry.IsDir() {
				continue
			}
			modDir := path.Join(top, entry.Name())
			if _, statErr := root.Stat(path.Join(modDir, "go.mod")); statErr == nil {
				paths = append(paths, modDir)
			}
		}
	}

	sort.Strings(paths)
	return paths, nil
}

func loadModule(
	ctx context.Context,
	root *os.Root,
	cleanRoot string,
	modPath string,
	tagSet map[string]bool,
	gitAvailable bool,
	runner CommandRunner,
) (Module, error) {
	var kind ModuleKind
	var name string
	var tagPrefix string

	switch {
	case strings.HasPrefix(modPath, "libs/"):
		kind = KindLib
		name = strings.TrimPrefix(modPath, "libs/")
		tagPrefix = modPath + "/"
	case strings.HasPrefix(modPath, "tools/"):
		kind = KindTool
		name = strings.TrimPrefix(modPath, "tools/")
		tagPrefix = modPath + "/"
	case strings.HasPrefix(modPath, "services/"):
		kind = KindService
		name = strings.TrimPrefix(modPath, "services/")
		tagPrefix = name + "/"
	default:
		return Module{}, fmt.Errorf("unexpected module directory %q", modPath)
	}

	modAbsDir := filepath.Join(cleanRoot, filepath.FromSlash(modPath))
	rawJSON, err := runner.Run(ctx, modAbsDir, []string{"GOWORK=off", "GOTOOLCHAIN=local"}, "go", "mod", "edit", "-json")
	if err != nil {
		return Module{}, fmt.Errorf("inspect %s/go.mod: %w", modPath, err)
	}

	var parsed goModJSON
	if uErr := json.Unmarshal(rawJSON, &parsed); uErr != nil {
		return Module{}, fmt.Errorf("decode go mod edit -json for %s: %w", modPath, uErr)
	}

	mod := Module{
		Path:       modPath,
		Name:       name,
		ImportPath: parsed.Module.Path,
		Kind:       kind,
		GoVersion:  parsed.Go,
		Toolchain:  parsed.Toolchain,
		TagPrefix:  tagPrefix,
		HasReplace: len(parsed.Replace) > 0,
	}

	for _, req := range parsed.Require {
		isInternal := strings.HasPrefix(req.Path, internalLibPrefix)
		if isInternal && pseudoVersionRe.MatchString(req.Version) {
			mod.HasPseudoInternal = true
		}
		mod.Requires = append(mod.Requires, ModRequire{
			Path:          req.Path,
			Version:       req.Version,
			Indirect:      req.Indirect,
			IsInternalLib: isInternal,
		})
	}

	verBytes, err := root.ReadFile(path.Join(modPath, "VERSION"))
	if err == nil {
		lineCount := strings.Count(strings.TrimSuffix(string(verBytes), "\n"), "\n") + 1
		if lineCount == 1 {
			if sv, parseErr := ParseSemVer(string(verBytes)); parseErr == nil {
				mod.CurrentVersion = sv
			}
		}
	}

	if mod.CurrentVersion != (SemVer{}) {
		mod.CurrentTag = mod.TagPrefix + mod.CurrentVersion.Tag()
		mod.CurrentTagExists = tagSet[mod.CurrentTag]
	}

	if gitAvailable && mod.CurrentTagExists {
		mod.ChangedSinceTag = checkChangedSinceTag(ctx, cleanRoot, mod.CurrentTag, modPath, runner)
	}

	if kind == KindService {
		dockerfileRel := path.Join(modPath, "Dockerfile")
		if dfBytes, dfErr := root.ReadFile(dockerfileRel); dfErr == nil {
			mod.HasDockerfile = true
			mod.DockerGoVersion, mod.DockerDistro, mod.DockerServiceVer = inspectDockerfile(string(dfBytes))
		}
	}

	return mod, nil
}

func checkChangedSinceTag(ctx context.Context, rootDir, tag, modPath string, runner CommandRunner) bool {
	if _, err := runner.Run(ctx, rootDir, nil, "git", "diff", "--quiet", tag, "HEAD", "--", modPath); err != nil {
		return true
	}
	statusOut, err := runner.Run(ctx, rootDir, nil, "git", "status", "--porcelain", "--", modPath)
	if err != nil {
		return false
	}
	return strings.TrimSpace(string(statusOut)) != ""
}

func inspectDockerfile(content string) (goVer, distro, svcVer string) {
	for line := range strings.SplitSeq(content, "\n") {
		if goVer == "" {
			if m := dockerFromGoRe.FindStringSubmatch(line); len(m) >= 2 {
				goVer = m[1]
				if len(m) >= 3 {
					distro = m[2]
				}
			}
		}
		if svcVer == "" {
			if m := dockerSvcVerRe.FindStringSubmatch(line); len(m) >= 2 {
				svcVer = m[1]
			}
		}
	}
	return goVer, distro, svcVer
}

// assignLayers computes topological wave layers across libs/* modules using
// Kahn's algorithm so Layer 0 libraries have zero internal libs/* deps, Layer 1
// depends only on Layer 0, and so on. Tools and services sit in maxLibLayer + 1.
func assignLayers(ws *Workspace) error {
	libIndices := make([]int, 0)
	libByImport := make(map[string]int)

	for i, m := range ws.Modules {
		if m.Kind == KindLib {
			libIndices = append(libIndices, i)
			libByImport[m.ImportPath] = i
		}
	}

	inDegree := make(map[int]int, len(libIndices))
	dependents := make(map[int][]int, len(libIndices))
	libLayer := make(map[int]int, len(libIndices))

	for _, idx := range libIndices {
		seenDeps := make(map[int]bool)
		for _, req := range ws.Modules[idx].Requires {
			depIdx, ok := libByImport[req.Path]
			if !ok || depIdx == idx || seenDeps[depIdx] {
				continue
			}
			seenDeps[depIdx] = true
			inDegree[idx]++
			dependents[depIdx] = append(dependents[depIdx], idx)
		}
	}

	queue := make([]int, 0, len(libIndices))
	for _, idx := range libIndices {
		if inDegree[idx] == 0 {
			queue = append(queue, idx)
			libLayer[idx] = 0
		}
	}

	processed := 0
	maxLibLayer := 0
	for len(queue) > 0 {
		curr := queue[0]
		queue = queue[1:]
		processed++
		if libLayer[curr] > maxLibLayer {
			maxLibLayer = libLayer[curr]
		}
		ws.Modules[curr].Layer = libLayer[curr]

		for _, dep := range dependents[curr] {
			candidateLayer := libLayer[curr] + 1
			if candidateLayer > libLayer[dep] {
				libLayer[dep] = candidateLayer
			}
			inDegree[dep]--
			if inDegree[dep] == 0 {
				queue = append(queue, dep)
			}
		}
	}

	if processed != len(libIndices) {
		return errors.New("cycle detected among internal libs/* dependencies")
	}

	downstreamLayer := 0
	if len(libIndices) > 0 {
		downstreamLayer = maxLibLayer + 1
	}
	for i := range ws.Modules {
		if ws.Modules[i].Kind != KindLib {
			ws.Modules[i].Layer = downstreamLayer
		}
	}

	return nil
}

// moduleRequires checks whether mod requires targetImport (either directly or
// indirectly when directOnly is false) and returns the currently pinned version.
func (m Module) requiresLib(targetImport string, directOnly bool) (pinned string, ok bool) {
	for _, req := range m.Requires {
		if req.Path != targetImport {
			continue
		}
		if directOnly && req.Indirect {
			return "", false
		}
		return req.Version, true
	}
	return "", false
}
