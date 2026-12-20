# PrincessPink Multi-Module Release Automation Guide

This guide explains how to prepare, verify, commit, and tag bulk releases across PrincessPink's standalone Go modules (`libs/*`, `tools/*`, and 50+ `services/*` microservices in Phases 2–5) using:

1. **`tools/releaseprep`** — our pure-Go release preparation engine (zero third-party dependencies, `os.Root` repository confinement, `GOWORK=off` CI parity).
2. **Root `Makefile` targets** — `make release-plan`, `make release-prep`, `make release-verify`, `make tag-missing`, and `make tag-push`.
3. **GitHub Actions workflow** — [`.github/workflows/prepare-release.yml`](../.github/workflows/prepare-release.yml) (`Prepare Release`), which prepares branches/PRs straight from the GitHub UI.

Whether **one `libs/*` shared library changes** (and dozens of microservices need new `VERSION`, `README.md`, `CHANGELOG.md`, `go.mod`/`go.sum`, and `Dockerfile` updates) or **a new Go toolchain release drops** (requiring workspace-wide upgrades), you no longer have to edit dozens of `VERSION`, `README.md`, `CHANGELOG.md`, `go.mod`, and `Dockerfile` files by hand. You run one command (or dispatch one workflow), review and push the commit to `origin`, and run `make tag-missing && make tag-push`.

---

## 1. Quick-Start Cheat Sheet

### Scenario A — Propagate a New `libs/*` Release to All Affected Microservices

Suppose `libs/crypto` was just bumped and tagged as `libs/crypto/v0.1.5` (on `origin/main` / `proxy.golang.org`):

```bash
# 1. Inspect the dependency graph & see which modules lag behind libs/*
make release-plan

# 2. Preview what will be updated (zero files written on disk)
make release-prep MODE=lib-bump LIB=libs/crypto DRY_RUN=1

# 3. Apply updates to all affected services (or SCOPE=services,tools)
make release-prep MODE=lib-bump LIB=libs/crypto SCOPE=services,tools ISSUE="#255"

# 4. Verify all VERSION / README.md / CHANGELOG.md / Dockerfile files & Go checks
make release-verify
make check

# 5. Commit and push to origin (or open PR & merge to main)
git add -A && git commit -m "chore(release): adopt libs/crypto v0.1.5 across services"
git push origin main

# 6. Batch-create all missing local tags and push them safely 1-by-1
make tag-missing
make tag-push
```

> **Multiple libraries at once?** Pass `LIB=libs/crypto,libs/uuid` or `LIB=all` (`--all-libs`) to update every downstream service in one pass. If you run `lib-bump` twice before tagging (for example, `libs/crypto` first and then `libs/config`), `releaseprep` detects that the service's `VERSION` is already untagged and **merges the new changelog entry into that unreleased version without double-bumping `0.1.5 -> 0.1.6`**.

---

### Scenario B — Upgrade the Go Version Across the Entire Workspace

Suppose Go `1.28.0` (or patch release `1.27.6`) is released:

```bash
# 1. Preview Go upgrade impact across workflows, templates, libs/*, tools/* & services/*
make release-prep MODE=go-upgrade TARGET_GO=1.28.0 DRY_RUN=1

# 2. Apply Go upgrade:
#    - Updates go.mod (`go 1.28.0`, `toolchain none`) across all modules
#    - Updates .github/workflows/*.yml, docs/templates/*-README.md, .golangci.yml & qodana.yaml
#    - Updates Go Baseline in module README.md files
#    - Updates services/*/Dockerfile `FROM golang:1.28.0-<distro>` & `ARG SERVICE_VERSION`
#    - Bumps VERSION + dated CHANGELOG.md for target services (SCOPE=services by default, or SCOPE=all)
#    - Prints any prose docs (README.md, AGENTS.md, etc.) still mentioning the old version
make release-prep MODE=go-upgrade TARGET_GO=1.28.0 SCOPE=services ISSUE="#300"

# 3. Review any flagged prose docs per docs/GO_UPGRADE_CHECKLIST.md §3.7, verify & commit
make release-verify
make check
git add -A && git commit -m "chore(go): upgrade Go toolchain baseline to 1.28.0"
git push origin main

# 4. Create & push release tags 1-by-1
make tag-missing
make tag-push
```

> **Path A vs. Path B (`docs/GO_UPGRADE_CHECKLIST.md` §3.3):**
> - **Security patch bump** (no `libs/*` code changes): `SCOPE=services` bumps container service releases while updating `libs/*` `go.mod` + `README.md` baselines cleanly.
> - **Major/minor Go upgrade where `libs/*` adopt new stdlib features**: bump/tag `libs/*` layer-by-layer (`--scope libs --layer 0`, then `--layer 1`, `--layer 2`), then run `MODE=lib-bump LIB=all` for `services`!

---

### Scenario C — Auto-Sync After Dependabot or Direct Edits (`sync-changed`)

When Dependabot (or manual feature work) already modified `go.mod` or Go source files inside several services without updating `VERSION`, `README.md`, or `CHANGELOG.md`:

```bash
# Preview modules that differ from their current Git release tag
make release-prep MODE=sync-changed SCOPE=services DRY_RUN=1

# Automatically extract go.mod dependency bumps into CHANGELOG.md and bump VERSION/README/Dockerfile
make release-prep MODE=sync-changed SCOPE=services
```

---

## 2. How Multi-Wave `libs/*` Propagation Works

PrincessPink keeps a strictly acyclic library hierarchy:

```text
Layer 0 (leaf libs)      : libs/uuid, libs/config, libs/crypto
Layer 1 (uses Layer 0)   : libs/logging, libs/telemetry
Layer 2 (uses Layers 0–1): libs/proto
Layer 3 (consumers)      : tools/*, services/* (50+ microservices in Phases 2–5)
```

Because CI builds every module standalone with `GOWORK=off` and rejects `replace` directives and pseudo-versions ([`ADR-0008`](architecture/ADR-0008-multi-module-makefile-build-automation.md), [`ADR-0009`](architecture/ADR-0009-github-actions-ci-cd.md)):

1. **`Layer 0` library changed?**
   - If you also want `Layer 1` / `Layer 2` libraries to adopt it first:
     1. Tag & push `Layer 0` (`make tag MODULE=libs/config && make tag-push MODULE=libs/config`).
     2. Run `make release-prep ARGS="lib-bump --lib libs/config --scope libs --layer 1"`, verify, push, `make tag-missing SCOPE=libs && make tag-push`.
     3. Repeat `--layer 2` if `libs/proto` depends on it.
     4. Run `make release-prep MODE=lib-bump LIB=all SCOPE=services,tools`.
   - If you only propagate directly to `services` without bumping intermediate `libs/*`, `releaseprep` automatically prints an advisory warning showing which intermediate `libs/*` layer still pins an older version.

2. **All `services/*` sit in Layer 3 together:**
   Once the `libs/*` tags are pushed to `origin`, **one single `lib-bump` run updates all 50+ affected microservices in parallel** (`--jobs 4` by default) in one PR/commit.

---

## 3. GitHub Actions Workflow (`Prepare Release`)

You can run the exact same engine directly in GitHub without running anything locally until tagging:

1. Open **Actions → Prepare Release → Run workflow** ([`.github/workflows/prepare-release.yml`](../.github/workflows/prepare-release.yml)).
2. Choose inputs:
   - **`mode`**: `lib-bump`, `go-upgrade`, or `sync-changed`
   - **`libs`**: e.g. `libs/crypto`, `libs/crypto@0.1.5,libs/proto@0.2.3`, or `all` (for `lib-bump`)
   - **`go_version`**: e.g. `1.28.0` (required for `go-upgrade`)
   - **`bump`**: `patch` *(default)*, `minor`, or `major`
   - **`scope`**: `services` *(default)*, `services,tools`, `libs`, or `all`
   - **`changelog_note`** / **`issue_ref`**: optional custom Keep a Changelog bullet & `#<issue>` tag
   - **`run_checks`**: run `make check` + `make doc` on every modified module before creating the PR (`true` by default)
   - **`dry_run`**: `true` *(default)* previews the exact table in the GitHub Job Summary without touching Git; uncheck (`false`) when ready to open the PR!
   - **`output_mode`**: `pull-request` *(default)* or `branch-push`
3. Review and merge the generated PR into `main`.
4. Pull `main` locally and tag + push:

```bash
git checkout main && git pull --ff-only origin main
make tag-missing
make tag-push
```

> **Note on Bot-Opened PRs & CI Triggers:** GitHub does not automatically trigger `pull_request` CI workflows when a PR is opened with the default `GITHUB_TOKEN`. Either add a repository secret named `RELEASE_PREP_TOKEN` (a fine-grained PAT with `Contents: Read & Write` and `Pull requests: Read & Write`), or close/reopen the bot PR / push an empty commit (`git commit --allow-empty -m "chore: trigger CI" && git push`).

---

## 4. Complete Command & Target Reference

### `Makefile` Targets

| Command | Purpose | Key Variables |
| :--- | :--- | :--- |
| `make release-plan` | Inspect workspace DAG, tag status (`TAGGED` / `MODIFIED_SINCE_TAG` / `UNRELEASED`), and outdated `libs/*` pins | `ARGS="--format json"` |
| `make release-prep` | Run `releaseprep` in `lib-bump`, `go-upgrade`, `sync-changed`, `bump`, or `tag-plan` mode | `MODE=`, `LIB=`, `TARGET_GO=`, `SCOPE=`, `BUMP=`, `NOTE=`, `ISSUE=`, `DRY_RUN=1`, `ARGS=` |
| `make release-verify` | Verify `VERSION`, `go.mod`, `README.md`, `CHANGELOG.md`, and Linux `Dockerfile` consistency | `ARGS="--strict"` or `ARGS="--format json"` |
| `make tag-missing` | Batch-create annotated Git tags for every module whose `VERSION` + dated `CHANGELOG.md` entry is not yet tagged | `SCOPE=all\|libs\|tools\|services`, `MODULE=`, `SERVICE=`, `DRY_RUN=1`, `ALLOW_DIRTY=1` |
| `make tag-push` | Push local tags **one-by-one** (`libs/*` → `tools/*` → `services/*`) so GitHub never drops tag triggers (>3 tags per push) | `REMOTE=origin`, `MODULE=`, `SERVICE=`, `DRY_RUN=1` |

### `releaseprep` Subcommands & Flags

Invoke directly via `make release-prep ARGS="..."` or `(cd tools/releaseprep && GOWORK=off go run ./cmd/releaseprep <subcommand> --root ../.. [flags])`:

- **`plan`**: `--root`, `--repo-url`, `--format text|json`
- **`lib-bump`**: `--lib <path[@ver]>` *(repeatable or comma-separated)*, `--all-libs`, `--scope services|tools|libs|all`, `--layer <N>`, `--direct-only`, `--skip-go-get`, `--goproxy <url>`, plus common flags
- **`go-upgrade`**: `--go-version <X.Y.Z>`, `--toolchain none|goX.Y.Z`, `--scope`, `--go-mod-scope`, `--layer <N>`, `--docker-distro <suffix>`, `--update-repo-files=true|false`, `--skip-tidy`, plus common flags
- **`sync-changed`**: `--scope`, `--include-untagged`, plus common flags
- **`bump`**: `--module <path|name>` *(repeatable or comma-separated)*, plus common flags
- **`verify`**: `--strict`, `--allow-unreleased`, `--format text|json`
- **`tag-plan`**: `--scope`, `--include-tagged`, `--format commands|tags|json`
- **`version`**: Print embedded version, Git commit, and build timestamp

**Common mutating flags:** `--bump patch|minor|major`, `--date YYYY-MM-DD`, `--section Changed|Added|Fixed|Security`, `--note "<bullet>"`, `--issue "#123"`, `--jobs 4`, `--force-bump`, `--dry-run`, `--format text|markdown|json`, `--report-file <path>`, `--summary-file <path>`.

---

## 5. Safety Guarantees & Troubleshooting

- **Strict `os.Root` Path Confinement:** All file edits stay inside `--root` using Go's `os.Root` and atomic temp-file + `fsync` + `rename` writes.
- **GitHub's 3-Tag-Per-Push Limit:** GitHub silently drops `push`/`create` workflow events when more than 3 tags are pushed in a single `git push`. **`make tag-push` always pushes 1 tag per `git push`**. If someone ever ran `git push --tags` manually and `release-service.yml` missed services, recover on `main` via **Actions → Release Service → Run workflow (`service=tagged`, `publish_tagged=true`)**.
- **`go get` fails because the new `libs/*` tag isn't on the proxy yet:**
  Ensure the library tag was pushed to `origin` (`make tag-push MODULE=libs/<name>`). If updating before Go's public proxy indexes a private mirror, pass `--goproxy direct` (or run metadata-only updates with `--skip-go-get` if `go.mod` was already updated).
- **`go mod tidy` fails during `go-upgrade` before the new Go binary is installed locally:**
  Pass `--skip-tidy` locally (or run via `.github/workflows/prepare-release.yml`, which automatically installs the target `go_version` via `actions/setup-go` before running `releaseprep`!).
- **Immutable Tags:** Published `libs/*` tags in `sum.golang.org` and `<service>/v*` tags are permanently immutable—never delete or force-move a published tag; always bump `VERSION` forward.
