// SPDX-License-Identifier: BSD-3-Clause

package releaseprep

import (
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

var (
	readmeVerLineRe = regexp.MustCompile(`^((?:[>-]\s+)?\*\*(?:Service |Module |Current )?Version:\*\*[^\n]*?\x60)(v?)(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(\x60[^\n]*)$`)
	readmeGoLineRe  = regexp.MustCompile(`^((?:[>-]\s+)?\*\*Go Baseline:\*\*[^\n]*?\bGo\s+\x60?)(1\.(?:0|[1-9][0-9]*)(?:\.(?:0|[1-9][0-9]*))?)(\+?\x60?[^\n]*)$`)

	changelogReleaseRe = regexp.MustCompile(`^## \[((?:0|[1-9][0-9]*)\.(?:0|[1-9][0-9]*)\.(?:0|[1-9][0-9]*))\](?:\s*-\s*([0-9]{4}-[0-9]{2}-[0-9]{2}))?\s*$`)
	changelogSubsecRe  = regexp.MustCompile(`^###\s+(.+?)\s*$`)
	changelogRefLinkRe = regexp.MustCompile(`^\[([^\]]+)\]:\s+(\S+)\s*$`)

	workflowGoVerRe      = regexp.MustCompile(`^(\s*GO_VERSION:\s*['"]?)(1\.(?:0|[1-9][0-9]*)(?:\.(?:0|[1-9][0-9]*))?)(['"]?\s*(?:#.*)?)$`)
	workflowHeaderGoRe   = regexp.MustCompile(`^(# using explicit Go )(1\.(?:0|[1-9][0-9]*)(?:\.(?:0|[1-9][0-9]*))?)(.*)$`)
	qodanaHeaderGoRe     = regexp.MustCompile(`^(# Run Qodana for Go in native mode.*Go )(1\.(?:0|[1-9][0-9]*)(?:\.(?:0|[1-9][0-9]*))?)(\+.*)$`)
	golangciHeaderGoRe   = regexp.MustCompile(`^(# alongside Go )(1\.(?:0|[1-9][0-9]*))(\+.*)$`)
	dockerFromReplaceRe  = regexp.MustCompile(`^(\s*FROM\s+(?:--platform=\S+\s+)?golang:)([0-9]+\.[0-9]+(?:\.[0-9]+)?)(-[A-Za-z0-9._-]+)?(.*)$`)
	dockerSvcArgReplace  = regexp.MustCompile(`^(\s*ARG\s+SERVICE_VERSION\s*=\s*)([^\s#]+)(.*)$`)
	goModDiffRemoveLibRe = regexp.MustCompile(`^-\s+(\S+)\s+(v\S+)`)
	goModDiffAddLibRe    = regexp.MustCompile(`^\+\s+(\S+)\s+(v\S+)`)
)

var canonicalChangelogOrder = []string{
	"Added",
	"Changed",
	"Deprecated",
	"Removed",
	"Fixed",
	"Security",
}

type readmeInspectResult struct {
	FoundVersion    string
	HasVersionLine  bool
	FoundGoBaseline string
	HasGoBaseline   bool
}

type changelogRelease struct {
	Version string
	Date    string
	Lines   []string
}

type changelogInspectResult struct {
	HasUnreleased   bool
	HasVersionEntry bool
	VersionDate     string
	UnreleasedLink  string
	VersionLink     string
}

// writeAtomicRootFile writes data to relPath inside root via a temporary file
// in the same directory followed by Sync, Close, and Rename.
func writeAtomicRootFile(root *os.Root, relPath string, data []byte, defaultPerm os.FileMode) (err error) {
	perm := defaultPerm
	if info, statErr := root.Stat(relPath); statErr == nil {
		if m := info.Mode().Perm(); m != 0 {
			perm = m
		}
	}

	dir := path.Dir(relPath)
	base := path.Base(relPath)
	if dir != "." && dir != "" {
		if mkErr := root.MkdirAll(dir, 0o755); mkErr != nil {
			return fmt.Errorf("ensure directory %s: %w", dir, mkErr)
		}
	}

	var (
		tmp    *os.File
		tmpRel string
	)
	for attempt := range 64 {
		candidate := path.Join(dir, "."+base+".tmp-"+strconv.Itoa(os.Getpid())+"-"+strconv.Itoa(attempt))
		f, openErr := root.OpenFile(candidate, os.O_CREATE|os.O_WRONLY|os.O_EXCL, perm)
		if openErr == nil {
			tmp = f
			tmpRel = candidate
			break
		}
		if !errors.Is(openErr, os.ErrExist) {
			return fmt.Errorf("create temp file for %s: %w", relPath, openErr)
		}
	}
	if tmp == nil {
		return fmt.Errorf("create temp file for %s: exhausted temporary filename attempts", relPath)
	}

	cleanupTmp := true
	defer func() {
		if cleanupTmp {
			if rmErr := root.Remove(tmpRel); rmErr != nil && !errors.Is(rmErr, os.ErrNotExist) {
				err = errors.Join(err, fmt.Errorf("remove temp file %s: %w", tmpRel, rmErr))
			}
		}
	}()

	if _, wErr := tmp.Write(data); wErr != nil {
		return errors.Join(fmt.Errorf("write temp file %s: %w", tmpRel, wErr), tmp.Close())
	}
	if syncErr := tmp.Sync(); syncErr != nil {
		return errors.Join(fmt.Errorf("fsync temp file %s: %w", tmpRel, syncErr), tmp.Close())
	}
	if closeErr := tmp.Close(); closeErr != nil {
		return fmt.Errorf("close temp file %s: %w", tmpRel, closeErr)
	}
	if renErr := root.Rename(tmpRel, relPath); renErr != nil {
		return fmt.Errorf("install file %s: %w", relPath, renErr)
	}
	cleanupTmp = false
	return nil
}

func inspectREADME(content string) readmeInspectResult {
	normalized := strings.ReplaceAll(content, "\r\n", "\n")
	var res readmeInspectResult
	for line := range strings.SplitSeq(normalized, "\n") {
		if !res.HasVersionLine {
			if m := readmeVerLineRe.FindStringSubmatch(line); len(m) == 7 {
				res.HasVersionLine = true
				res.FoundVersion = m[3] + "." + m[4] + "." + m[5]
			}
		}
		if !res.HasGoBaseline {
			if m := readmeGoLineRe.FindStringSubmatch(line); len(m) == 4 {
				res.HasGoBaseline = true
				res.FoundGoBaseline = m[2]
			}
		}
	}
	return res
}

func updateREADME(content, newVer, newGoVersion string, updateVer, updateGo bool) (updated string, changed, foundVer, foundGo bool, err error) {
	hasCRLF := strings.Contains(content, "\r\n")
	normalized := strings.ReplaceAll(content, "\r\n", "\n")
	lines := strings.Split(normalized, "\n")

	for i, line := range lines {
		if !foundVer {
			if m := readmeVerLineRe.FindStringSubmatch(line); len(m) == 7 {
				foundVer = true
				if updateVer {
					nextLine := m[1] + m[2] + newVer + m[6]
					if nextLine != line {
						lines[i] = nextLine
						changed = true
					}
				}
			}
		}
		if !foundGo {
			if m := readmeGoLineRe.FindStringSubmatch(line); len(m) == 4 {
				foundGo = true
				if updateGo && newGoVersion != "" {
					nextLine := m[1] + newGoVersion + m[3]
					if nextLine != line {
						lines[i] = nextLine
						changed = true
					}
				}
			}
		}
	}

	if updateVer && !foundVer {
		return content, false, false, foundGo, errors.New("README.md does not contain a recognized version header line (for example, '- **Service Version:** [`VERSION`](VERSION) (`0.1.0`, ...)')")
	}

	joined := strings.Join(lines, "\n")
	if hasCRLF {
		joined = strings.ReplaceAll(joined, "\n", "\r\n")
	}
	return joined, changed, foundVer, foundGo, nil
}

func inspectCHANGELOG(content string, ver SemVer) changelogInspectResult {
	normalized := strings.ReplaceAll(content, "\r\n", "\n")
	lines := strings.Split(normalized, "\n")
	verStr := ver.String()

	var res changelogInspectResult
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.EqualFold(trimmed, "## [Unreleased]") {
			res.HasUnreleased = true
			continue
		}
		if m := changelogReleaseRe.FindStringSubmatch(trimmed); len(m) == 3 {
			if m[1] == verStr {
				res.HasVersionEntry = true
				res.VersionDate = m[2]
			}
			continue
		}
		if m := changelogRefLinkRe.FindStringSubmatch(trimmed); len(m) == 3 {
			if strings.EqualFold(m[1], "Unreleased") {
				res.UnreleasedLink = m[2]
			} else if m[1] == verStr {
				res.VersionLink = m[2]
			}
		}
	}
	return res
}

func normalizeBullet(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	if !strings.HasPrefix(trimmed, "- ") && !strings.HasPrefix(trimmed, "* ") {
		return "- " + trimmed
	}
	if strings.HasPrefix(trimmed, "* ") {
		return "- " + strings.TrimSpace(strings.TrimPrefix(trimmed, "* "))
	}
	return trimmed
}

func updateCHANGELOG(content, tagPrefix, repoURL string, newVer SemVer, date, section string, bullets []string) (updated string, changed bool, err error) {
	if strings.TrimSpace(section) == "" {
		section = "Changed"
	}
	repoURL = strings.TrimRight(strings.TrimSpace(repoURL), "/")
	if repoURL == "" {
		repoURL = DefaultRepoURL
	}

	hasCRLF := strings.Contains(content, "\r\n")
	normalized := strings.ReplaceAll(content, "\r\n", "\n")
	allLines := strings.Split(normalized, "\n")

	// Split trailing Keep a Changelog reference links ([Unreleased]: ..., [0.1.0]: ...)
	// from the main document body without disturbing links inside prose.
	linksMap := make(map[string]string)
	bodyEnd := len(allLines)
	for bodyEnd > 0 {
		trimmed := strings.TrimSpace(allLines[bodyEnd-1])
		if trimmed == "" {
			bodyEnd--
			continue
		}
		if m := changelogRefLinkRe.FindStringSubmatch(trimmed); len(m) == 3 {
			linksMap[m[1]] = m[2]
			bodyEnd--
			continue
		}
		break
	}

	bodyLines := slices.Clone(allLines[:bodyEnd])
	for len(bodyLines) > 0 && strings.TrimSpace(bodyLines[len(bodyLines)-1]) == "" {
		bodyLines = bodyLines[:len(bodyLines)-1]
	}

	unreleasedIdx := -1
	firstReleaseIdx := -1
	for i, line := range bodyLines {
		trimmed := strings.TrimSpace(line)
		if unreleasedIdx == -1 && strings.EqualFold(trimmed, "## [Unreleased]") {
			unreleasedIdx = i
			continue
		}
		if firstReleaseIdx == -1 && changelogReleaseRe.MatchString(trimmed) {
			firstReleaseIdx = i
		}
	}

	var (
		preamble          []string
		unreleasedComment []string
		promotedRaw       []string
		releaseStart      int
	)

	switch {
	case unreleasedIdx >= 0:
		preamble = slices.Clone(bodyLines[:unreleasedIdx])
		unreleasedEnd := len(bodyLines)
		if firstReleaseIdx > unreleasedIdx {
			unreleasedEnd = firstReleaseIdx
		}
		unreleasedComment, promotedRaw = splitUnreleasedCommentAndItems(bodyLines[unreleasedIdx+1 : unreleasedEnd])
		releaseStart = unreleasedEnd
	case firstReleaseIdx >= 0:
		preamble = slices.Clone(bodyLines[:firstReleaseIdx])
		releaseStart = firstReleaseIdx
	default:
		preamble = slices.Clone(bodyLines)
		releaseStart = len(bodyLines)
	}

	releases := parseChangelogReleases(bodyLines[releaseStart:])
	cleanBullets := make([]string, 0, len(bullets))
	for _, b := range bullets {
		if nb := normalizeBullet(b); nb != "" {
			cleanBullets = append(cleanBullets, nb)
		}
	}

	verStr := newVer.String()
	existingIdx := -1
	for i := range releases {
		if releases[i].Version == verStr {
			existingIdx = i
			break
		}
	}

	if existingIdx >= 0 {
		if date != "" {
			releases[existingIdx].Date = date
		}
		merged := mergeReleaseLines(releases[existingIdx].Lines, promotedRaw, section, cleanBullets)
		releases[existingIdx].Lines = merged
	} else {
		merged := mergeReleaseLines(nil, promotedRaw, section, cleanBullets)
		newRel := changelogRelease{
			Version: verStr,
			Date:    date,
			Lines:   merged,
		}
		releases = append([]changelogRelease{newRel}, releases...)
	}

	// Reassemble document cleanly.
	for len(preamble) > 0 && strings.TrimSpace(preamble[len(preamble)-1]) == "" {
		preamble = preamble[:len(preamble)-1]
	}

	out := make([]string, 0, len(allLines)+16)
	if len(preamble) > 0 {
		out = append(out, preamble...)
		out = append(out, "")
	}
	out = append(out, "## [Unreleased]")
	if len(unreleasedComment) > 0 {
		out = append(out, "")
		out = append(out, unreleasedComment...)
	}

	for _, rel := range releases {
		out = append(out, "")
		header := fmt.Sprintf("## [%s]", rel.Version)
		if rel.Date != "" {
			header += " - " + rel.Date
		}
		out = append(out, header)
		if len(rel.Lines) > 0 {
			out = append(out, "")
			out = append(out, rel.Lines...)
		}
	}

	// Rebuild reference links at the bottom.
	if len(releases) > 0 {
		topVer := releases[0].Version
		out = append(out, "")
		out = append(out, fmt.Sprintf("[Unreleased]: %s/compare/%sv%s...HEAD", repoURL, tagPrefix, topVer))
		for i, rel := range releases {
			linkURL, ok := linksMap[rel.Version]
			if !ok || rel.Version == verStr {
				if i+1 < len(releases) {
					prevVer := releases[i+1].Version
					linkURL = fmt.Sprintf("%s/compare/%sv%s...%sv%s", repoURL, tagPrefix, prevVer, tagPrefix, rel.Version)
				} else {
					linkURL = fmt.Sprintf("%s/releases/tag/%sv%s", repoURL, tagPrefix, rel.Version)
				}
			}
			out = append(out, fmt.Sprintf("[%s]: %s", rel.Version, linkURL))
		}
	}

	rendered := strings.Join(out, "\n") + "\n"
	if hasCRLF {
		rendered = strings.ReplaceAll(rendered, "\n", "\r\n")
	}
	return rendered, rendered != content, nil
}

func splitUnreleasedCommentAndItems(lines []string) (comments, items []string) {
	inComment := false
	seenContent := false
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if !seenContent && (inComment || strings.HasPrefix(trimmed, "<!--")) {
			comments = append(comments, line)
			if strings.Contains(trimmed, "-->") {
				inComment = false
			} else {
				inComment = true
			}
			continue
		}
		if trimmed == "" && !seenContent {
			continue
		}
		seenContent = true
		items = append(items, line)
	}
	for len(items) > 0 && strings.TrimSpace(items[len(items)-1]) == "" {
		items = items[:len(items)-1]
	}
	return comments, items
}

func parseChangelogReleases(lines []string) []changelogRelease {
	var releases []changelogRelease
	var current *changelogRelease
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if m := changelogReleaseRe.FindStringSubmatch(trimmed); len(m) == 3 {
			if current != nil {
				current.Lines = trimOuterBlankLines(current.Lines)
				releases = append(releases, *current)
			}
			current = &changelogRelease{
				Version: m[1],
				Date:    m[2],
			}
			continue
		}
		if current != nil {
			current.Lines = append(current.Lines, line)
		}
	}
	if current != nil {
		current.Lines = trimOuterBlankLines(current.Lines)
		releases = append(releases, *current)
	}
	return releases
}

func trimOuterBlankLines(lines []string) []string {
	start := 0
	for start < len(lines) && strings.TrimSpace(lines[start]) == "" {
		start++
	}
	end := len(lines)
	for end > start && strings.TrimSpace(lines[end-1]) == "" {
		end--
	}
	return slices.Clone(lines[start:end])
}

func mergeReleaseLines(existing, promoted []string, targetSection string, newBullets []string) []string {
	secMap := make(map[string][]string)
	var extraOrder []string

	consume := func(lines []string) {
		curSec := ""
		var ungrouped []string
		for _, line := range lines {
			trimmed := strings.TrimSpace(line)
			if trimmed == "" {
				continue
			}
			if m := changelogSubsecRe.FindStringSubmatch(trimmed); len(m) == 2 {
				curSec = m[1]
				if !slices.Contains(canonicalChangelogOrder, curSec) && !slices.Contains(extraOrder, curSec) {
					extraOrder = append(extraOrder, curSec)
				}
				continue
			}
			if curSec == "" {
				ungrouped = append(ungrouped, line)
				continue
			}
			appendUniqueLine(secMap, curSec, line)
		}
		for _, line := range ungrouped {
			appendUniqueLine(secMap, targetSection, line)
		}
	}

	consume(existing)
	consume(promoted)

	if len(newBullets) > 0 {
		if !slices.Contains(canonicalChangelogOrder, targetSection) && !slices.Contains(extraOrder, targetSection) {
			extraOrder = append(extraOrder, targetSection)
		}
		for _, b := range newBullets {
			appendUniqueLine(secMap, targetSection, b)
		}
	}

	var orderedSections []string
	for _, s := range canonicalChangelogOrder {
		if len(secMap[s]) > 0 {
			orderedSections = append(orderedSections, s)
		}
	}
	for _, s := range extraOrder {
		if len(secMap[s]) > 0 {
			orderedSections = append(orderedSections, s)
		}
	}

	var out []string
	for i, s := range orderedSections {
		if i > 0 {
			out = append(out, "")
		}
		out = append(out, "### "+s)
		out = append(out, "")
		out = append(out, secMap[s]...)
	}
	return out
}

func appendUniqueLine(secMap map[string][]string, sec, line string) {
	norm := strings.TrimSpace(line)
	for _, existing := range secMap[sec] {
		if strings.TrimSpace(existing) == norm {
			return
		}
	}
	secMap[sec] = append(secMap[sec], line)
}

func updateDockerfile(content, newGoVersion, newDistro, newSvcVer string, updateGo, updateSvcVer bool) (updated string, changed bool) {
	hasCRLF := strings.Contains(content, "\r\n")
	normalized := strings.ReplaceAll(content, "\r\n", "\n")
	lines := strings.Split(normalized, "\n")

	for i, line := range lines {
		if updateGo && newGoVersion != "" {
			if m := dockerFromReplaceRe.FindStringSubmatch(line); len(m) == 5 {
				distro := m[3]
				if newDistro != "" {
					cleanDistro := strings.TrimPrefix(newDistro, "-")
					distro = "-" + cleanDistro
				}
				nextLine := m[1] + newGoVersion + distro + m[4]
				if nextLine != line {
					lines[i] = nextLine
					changed = true
				}
			}
		}
		if updateSvcVer && newSvcVer != "" {
			if m := dockerSvcArgReplace.FindStringSubmatch(line); len(m) == 4 {
				nextLine := m[1] + newSvcVer + m[3]
				if nextLine != line {
					lines[i] = nextLine
					changed = true
				}
			}
		}
	}

	joined := strings.Join(lines, "\n")
	if hasCRLF {
		joined = strings.ReplaceAll(joined, "\n", "\r\n")
	}
	return joined, changed
}

func updateRepoGoBaselineFiles(root *os.Root, newGo SemVer) ([]string, error) {
	var updatedFiles []string
	newGoStr := newGo.String()
	newMinorStr := fmt.Sprintf("%d.%d", newGo.Major, newGo.Minor)

	workflowFiles := []string{
		".github/workflows/ci.yml",
		".github/workflows/release-service.yml",
		".github/workflows/security.yml",
		".github/workflows/prepare-release.yml",
	}
	for _, rel := range workflowFiles {
		data, err := root.ReadFile(rel)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return updatedFiles, fmt.Errorf("read %s: %w", rel, err)
		}
		next, changed := transformLines(string(data), func(line string) string {
			if m := workflowGoVerRe.FindStringSubmatch(line); len(m) == 4 {
				return m[1] + newGoStr + m[3]
			}
			if m := workflowHeaderGoRe.FindStringSubmatch(line); len(m) == 4 {
				return m[1] + newGoStr + m[3]
			}
			return line
		})
		if changed {
			if wErr := writeAtomicRootFile(root, rel, []byte(next), 0o644); wErr != nil {
				return updatedFiles, wErr
			}
			updatedFiles = append(updatedFiles, rel)
		}
	}

	templateFiles := []string{
		"docs/templates/lib-README.md",
		"docs/templates/service-README.md",
	}
	for _, rel := range templateFiles {
		data, err := root.ReadFile(rel)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return updatedFiles, fmt.Errorf("read %s: %w", rel, err)
		}
		next, changed, _, _, uErr := updateREADME(string(data), "", newGoStr, false, true)
		if uErr != nil {
			return updatedFiles, fmt.Errorf("update %s: %w", rel, uErr)
		}
		if changed {
			if wErr := writeAtomicRootFile(root, rel, []byte(next), 0o644); wErr != nil {
				return updatedFiles, wErr
			}
			updatedFiles = append(updatedFiles, rel)
		}
	}

	if data, err := root.ReadFile("qodana.yaml"); err == nil {
		next, changed := transformLines(string(data), func(line string) string {
			if m := qodanaHeaderGoRe.FindStringSubmatch(line); len(m) == 4 {
				return m[1] + newGoStr + m[3]
			}
			return line
		})
		if changed {
			if wErr := writeAtomicRootFile(root, "qodana.yaml", []byte(next), 0o644); wErr != nil {
				return updatedFiles, wErr
			}
			updatedFiles = append(updatedFiles, "qodana.yaml")
		}
	}

	if data, err := root.ReadFile(".golangci.yml"); err == nil {
		next, changed := transformLines(string(data), func(line string) string {
			if m := golangciHeaderGoRe.FindStringSubmatch(line); len(m) == 4 {
				return m[1] + newMinorStr + m[3]
			}
			return line
		})
		if changed {
			if wErr := writeAtomicRootFile(root, ".golangci.yml", []byte(next), 0o644); wErr != nil {
				return updatedFiles, wErr
			}
			updatedFiles = append(updatedFiles, ".golangci.yml")
		}
	}

	return updatedFiles, nil
}

func transformLines(content string, fn func(string) string) (string, bool) {
	hasCRLF := strings.Contains(content, "\r\n")
	normalized := strings.ReplaceAll(content, "\r\n", "\n")
	lines := strings.Split(normalized, "\n")
	changed := false
	for i, line := range lines {
		next := fn(line)
		if next != line {
			lines[i] = next
			changed = true
		}
	}
	joined := strings.Join(lines, "\n")
	if hasCRLF {
		joined = strings.ReplaceAll(joined, "\n", "\r\n")
	}
	return joined, changed
}

// scanProseDocsForGoVersion finds repository documentation files outside module
// directories that still mention oldGoVersion so maintainers can complete
// docs/GO_UPGRADE_CHECKLIST.md §3.7 cleanly.
func scanProseDocsForGoVersion(root *os.Root, oldGoVersion string) []string {
	if oldGoVersion == "" {
		return nil
	}
	candidates := []string{
		"README.md",
		"AGENTS.md",
		"CONTRIBUTING.md",
		"SECURITY.md",
		"Makefile",
		"docs/GO_UPGRADE_CHECKLIST.md",
		"docs/DEVELOPER_GUIDE.md",
		"docs/SETUP.md",
		"docs/Concept.md",
		"docs/ROADMAP.md",
		"docs/RELEASE_AUTOMATION.md",
		".github/ISSUE_TEMPLATE/bug_report.md",
		".github/ISSUE_TEMPLATE/go_upgrade.md",
		".github/PULL_REQUEST_TEMPLATE.md",
	}

	var hits []string
	for _, rel := range candidates {
		data, err := root.ReadFile(rel)
		if err != nil {
			continue
		}
		if strings.Contains(string(data), oldGoVersion) {
			hits = append(hits, rel)
		}
	}
	return hits
}

// extractGoModUpdatesFromDiff parses `git diff <tag>..HEAD -- <mod>/go.mod` output
// to summarize upgraded dependencies as Keep a Changelog bullets.
func extractGoModUpdatesFromDiff(diffText, repoURL string) []string {
	removed := make(map[string]string)
	added := make(map[string]string)

	for line := range strings.SplitSeq(diffText, "\n") {
		if strings.HasPrefix(line, "---") || strings.HasPrefix(line, "+++") {
			continue
		}
		if m := goModDiffRemoveLibRe.FindStringSubmatch(line); len(m) == 3 {
			removed[m[1]] = m[2]
		}
		if m := goModDiffAddLibRe.FindStringSubmatch(line); len(m) == 3 {
			added[m[1]] = m[2]
		}
	}

	var paths []string
	for p := range added {
		paths = append(paths, p)
	}
	slices.Sort(paths)

	var bullets []string
	for _, depPath := range paths {
		newVer := added[depPath]
		oldVer := removed[depPath]
		if oldVer == newVer {
			continue
		}
		if shortLib, ok := strings.CutPrefix(depPath, internalModulePrefix); ok && strings.HasPrefix(shortLib, "libs/") {
			bullets = append(bullets, formatLibBumpBullet(shortLib, oldVer, newVer, repoURL, ""))
			continue
		}
		if oldVer != "" {
			bullets = append(bullets, fmt.Sprintf("Bumped `%s` from `%s` to `%s`.", depPath, oldVer, newVer))
		} else {
			bullets = append(bullets, fmt.Sprintf("Added `%s` `%s`.", depPath, newVer))
		}
	}
	return bullets
}

func formatLibBumpBullet(libPath, oldVer, newVer, repoURL, issueRef string) string {
	cleanNew := "v" + strings.TrimPrefix(strings.TrimSpace(newVer), "v")
	cleanOld := ""
	if strings.TrimSpace(oldVer) != "" {
		cleanOld = "v" + strings.TrimPrefix(strings.TrimSpace(oldVer), "v")
	}

	repoURL = strings.TrimRight(strings.TrimSpace(repoURL), "/")
	if repoURL == "" {
		repoURL = DefaultRepoURL
	}

	var bullet string
	if cleanOld != "" && cleanOld != cleanNew {
		compareURL := fmt.Sprintf("%s/compare/%s/%s...%s/%s", repoURL, libPath, cleanOld, libPath, cleanNew)
		bullet = fmt.Sprintf("Bumped `%s` from `%s` to [`%s`](%s).", libPath, cleanOld, cleanNew, compareURL)
	} else {
		tagURL := fmt.Sprintf("%s/releases/tag/%s/%s", repoURL, libPath, cleanNew)
		bullet = fmt.Sprintf("Bumped `%s` to [`%s`](%s).", libPath, cleanNew, tagURL)
	}

	if ref := strings.TrimSpace(issueRef); ref != "" {
		bullet = strings.TrimSuffix(bullet, ".") + fmt.Sprintf(" (%s).", ref)
	}
	return bullet
}

func cleanIssueNoteSuffix(bullet, issueRef string) string {
	ref := strings.TrimSpace(issueRef)
	if ref == "" {
		return bullet
	}
	trimmed := strings.TrimSpace(bullet)
	if strings.Contains(trimmed, ref) {
		return trimmed
	}
	if strings.HasSuffix(trimmed, ".") {
		return strings.TrimSuffix(trimmed, ".") + fmt.Sprintf(" (%s).", ref)
	}
	return trimmed + fmt.Sprintf(" (%s)", ref)
}

func resolveRelativePath(cleanPath string) string {
	return filepath.ToSlash(filepath.Clean(cleanPath))
}
