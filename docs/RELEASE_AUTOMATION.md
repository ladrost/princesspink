# PrincessPink Multi-Module Release Automation Guide

This guide explains how to prepare, verify, commit, and tag bulk releases across PrincessPink's standalone Go modules (`libs/*`, `tools/*`, and 50+ `services/*` microservices in Phases 2–5) using:

1. **`tools/releaseprep`** — our pure-Go release preparation engine (zero third-party dependencies, `os.Root` repository confinement, `GOWORK=off` CI parity).
2. **Root `Makefile` targets** — `make release-plan`, `make release-prep`, `make release-verify`, `make tag-missing`, and `make tag-push`.
3. **GitHub Actions workflow** — [`.github/workflows/prepare-release.yml`](../.github/workflows/prepare-release.yml) (`Prepare Release`), which prepares branches/PRs straight from the GitHub UI.

Whether **one `libs/*` shared library changes** (and dozens of microservices need new `VERSION`, `README.md`, `CHANGELOG.md`, `go.mod`/`go.sum`, and `Dockerfile` updates) or **a new Go toolchain release drops** (requiring workspace-wide upgrades), you no longer have to edit dozens of `VERSION`, `README.md`, `CHANGELOG.md`, `go.mod`, and `Dockerfile` files by hand. Use **`.github/workflows/prepare-release.yml`** (or scoped **`Makefile`** commands) to prepare focused PRs per wave/scope—see [§3 How `.github/workflows/prepare-release.yml` Fits Into the Workflow](#3-how-githubworkflowsprepare-releaseyml-fits-into-the-workflow)—then pull `main` and run `make tag-missing && make tag-push`.

---

## 1. Quick-Start Cheat Sheet

> **1-PR vs. 2-PR Rule (and Why Local Commands Can Accumulate Into One PR):**
> - **1 PR (no second `prepare-release.yml` PR needed):** (a) a single-service PR that already prepares its own bump (`make release-prep MODE=bump SERVICE=<svc>`), or (b) a standalone `libs/*` PR (`make release-prep MODE=bump MODULE=libs/<name>`) when no downstream modules need to adopt it yet. After merging to `main`, pull `main` and tag/push directly.
> - **2+ PRs ([`.github/workflows/prepare-release.yml`](../.github/workflows/prepare-release.yml) or a dedicated post-merge branch):** (a) **`lib-bump`** (PR 1 merges & tags the shared library; PR 2+ adopts it downstream because `GOWORK=off` forbids `replace` directives and pseudo-versions), and (b) **`sync-changed`** (PR 1 merged Dependabot/feature edits without version bumps; PR 2 adds the `VERSION`, dated `CHANGELOG.md`, `README.md`, and `Dockerfile` metadata required before tagging).
> - **Direct PR from `main` (no prior PR):** **`go-upgrade`** (`prepare-release.yml` or a local `MODE=go-upgrade` branch creates PR 1 straight from `main`).
> - Running `make release-prep` locally modifies your active working tree directly—chaining multiple scopes or waves on one branch without branching/merging/tagging puts **all** edits into **one single PR**. See [§3](#3-how-githubworkflowsprepare-releaseyml-fits-into-the-workflow) to split PRs cleanly.
> - **Per-module changelogs only:** `tools/releaseprep` and `prepare-release.yml` update **only** `(libs|tools|services)/*/CHANGELOG.md` and intentionally never modify root [`CHANGELOG.md`](../CHANGELOG.md) (which is reserved for Phase/Wave sign-offs, accepted ADRs, root tooling/Compose changes, and manual Go baseline notes per [`docs/GO_UPGRADE_CHECKLIST.md` §3.7](GO_UPGRADE_CHECKLIST.md#37-synchronize-documentation--issuepr-templates)).

### Scenario A — Single-Module Self-Contained Release (`MODE=bump`, 1-PR Flow)

When a single microservice PR already includes its own release bump (or you are releasing one `libs/*` module without downstream adoption yet), **no second PR is needed**:

```bash
# 1. On your feature/library branch, preview & prepare VERSION / README.md / CHANGELOG.md / Dockerfile
make release-prep MODE=bump SERVICE=user-admin ISSUE="#255" DRY_RUN=1
make release-prep MODE=bump SERVICE=user-admin ISSUE="#255"
# (For a standalone library PR instead: make release-prep MODE=bump MODULE=libs/crypto ISSUE="#255")

# 2. Verify metadata consistency & module quality gates, then open PR 1 and merge to main
make release-verify
make check SERVICE=user-admin

# 3. After PR 1 merges to main: pull main, create the tag & push safely 1-by-1
git checkout main && git pull --ff-only origin main
make tag SERVICE=user-admin
make tag-push SERVICE=user-admin
```

---

### Scenario B — Propagate a New `libs/*` Release to Downstream Consumers (`lib-bump`, 2-PR Flow)

Because `.github/workflows/ci.yml` enforces `GOWORK=off` and forbids `replace` directives and `v0.0.0-` internal pseudo-versions, downstream `go.mod` files cannot resolve `libs/crypto@v0.1.5` until **PR 1** merges to `main` and **`libs/crypto/v0.1.5` is tagged and pushed**:

```bash
# --- PR 1: Library Change & Release ---
# 1. Implement your libs/crypto change, bump libs/crypto metadata, verify standalone & merge PR 1 to main
make release-prep MODE=bump MODULE=libs/crypto ISSUE="#255"
GOWORK=off make check MODULE=libs/crypto
# (Open PR 1 -> ci.yml passes -> merge to main)

# 2. Tag & push the immutable library tag from main (required before downstream `go get` can resolve it)
git checkout main && git pull --ff-only origin main
make tag MODULE=libs/crypto
make tag-push MODULE=libs/crypto

# --- PR 2: Downstream Adoption (prefer `.github/workflows/prepare-release.yml` on `main`, OR run locally) ---
# 3. Inspect the dependency graph & preview affected services/tools (zero files written on disk)
make release-plan
make release-prep MODE=lib-bump LIB=libs/crypto SCOPE=services,tools DRY_RUN=1

# 4. Apply updates across affected services and tools on a dedicated adoption branch
git checkout -b chore/adopt-libs-crypto-v0.1.5
make release-prep MODE=lib-bump LIB=libs/crypto SCOPE=services,tools ISSUE="#255"

# 5. Verify all VERSION / README.md / CHANGELOG.md / Dockerfile files & Go checks
make release-verify
make check

# 6. Commit, push branch, open PR 2 & merge to main
git add -A && git commit -m "chore(release): adopt libs/crypto v0.1.5 across services and tools"
git push -u origin chore/adopt-libs-crypto-v0.1.5

# 7. After PR 2 merges to main: pull main, batch-create missing tags & push safely 1-by-1
git checkout main && git pull --ff-only origin main
make tag-missing          # Note: SCOPE= takes all|libs|tools|services (not comma-separated 'services,tools')
make tag-push
```

> **Tip:** You can replace steps 3–6 locally by dispatching [`.github/workflows/prepare-release.yml`](../.github/workflows/prepare-release.yml) on `main` (`mode=lib-bump`, `libs=libs/crypto`, `scope=services,tools`) after step 2!
>
> **Multiple libraries at once?** Pass `LIB=libs/crypto,libs/uuid` or `LIB=all` (`--all-libs`) to update every downstream service/tool in one pass. If you run `lib-bump` twice before tagging (for example, `libs/crypto` first and then `libs/config`), `releaseprep` detects that the module's `VERSION` is already untagged and **merges the new changelog entry into that unreleased version without double-bumping `0.1.5 -> 0.1.6`**.

---

### Scenario C — Upgrade the Go Version Across the Entire Workspace (`go-upgrade`)

Unlike `lib-bump` and `sync-changed`, **`go-upgrade` starts straight from `main` with no prior PR**—`.github/workflows/prepare-release.yml` (or a local `MODE=go-upgrade` branch) creates the initial PR directly from `main`. Suppose Go `1.28.0` (or security patch `1.27.6`) is released:

```bash
# 1. Preview Go upgrade impact across workflows, templates, libs/*, tools/* & services/*
make release-prep MODE=go-upgrade TARGET_GO=1.28.0 DRY_RUN=1

# 2. Apply Go upgrade on a dedicated branch:
#    - Updates go.mod (`go 1.28.0`, `toolchain none`) across `--go-mod-scope` (`all` by default)
#    - Updates .github/workflows/*.yml, docs/templates/*-README.md, .golangci.yml & qodana.yaml
#    - Updates Go Baseline in module README.md files
#    - Updates services/*/Dockerfile `FROM golang:1.28.0-<distro>` & `ARG SERVICE_VERSION`
#    - Bumps VERSION + dated CHANGELOG.md for `--scope` (`services` by default, or `services,tools` / `all`)
#    - Prints any prose docs (README.md, AGENTS.md, etc.) still mentioning the outgoing Go version
git checkout -b chore/go-1.28.0-upgrade
make release-prep MODE=go-upgrade TARGET_GO=1.28.0 SCOPE=services ISSUE="#300"

# 3. Review any flagged prose docs per docs/GO_UPGRADE_CHECKLIST.md §3.7 (incl. recording the Go upgrade in root CHANGELOG.md), verify, open PR & merge
make release-verify
make check
git add -A && git commit -m "chore(go): upgrade Go toolchain baseline to 1.28.0"
git push -u origin chore/go-1.28.0-upgrade

# 4. After PR merges to main: pull main, create & push release tags 1-by-1
git checkout main && git pull --ff-only origin main
make tag-missing
make tag-push
```

> **Understanding `SCOPE=services` vs. `SCOPE=all`:** Even when `SCOPE=services`, `--go-mod-scope` still defaults to `all`, so `libs/*/go.mod`, `tools/*/go.mod`, and their `README.md` `Go Baseline` lines also update (`action: baseline-only`) without bumping their `VERSION`/`CHANGELOG.md` (leaving `libs/*` as `MODIFIED_SINCE_TAG` under Path B until their next `libs/*` release, whereas `SCOPE=all` prepares releases for everything).
>
> **Path A vs. Path B (`docs/GO_UPGRADE_CHECKLIST.md` §3.3) & Splitting PRs:**
> - **Path B (security patch bump, zero `libs/*` code changes):** Dispatch [`.github/workflows/prepare-release.yml`](../.github/workflows/prepare-release.yml) (`mode=go-upgrade`, `go_version=1.27.6`, `scope=services`; requires `RELEASE_PREP_TOKEN` with `Workflows: Read & Write` because `.github/workflows/*.yml` files are updated) and handle any flagged prose docs in a small follow-up PR.
> - **Path A (minor/major Go upgrade where `libs/*` bump or adopt new stdlib features):** `go-upgrade` only runs `go mod edit`/`go mod tidy` (never `go get` on `libs/*`), while `lib-bump` only updates `libs/*` pins (never `go` directives, `Dockerfile`s, or workflows). Therefore, split into sequential wave PRs pairing both where needed:
>   1. **Wave 0 (`Layer 0`):** `make release-prep ARGS="go-upgrade --go-version 1.28.0 --scope libs --go-mod-scope libs --layer 0"` (keeps `--update-repo-files=true` so CI immediately switches to Go `1.28.0`) → merge & tag Layer 0.
>   2. **Waves 1–2 (`Layer 1`, then `Layer 2`):** On each wave branch, run `go-upgrade --go-version 1.28.0 --scope libs --go-mod-scope libs --layer <N> --update-repo-files=false` **followed by** `lib-bump --lib <upstream-libs> --scope libs --layer <N>` (no double-bump because `VERSION` is still untagged!), then merge & tag that layer.
>   3. **Wave 3 (`services` & `tools`):** Run `go-upgrade` (`SCOPE=services,tools`) **and** `lib-bump` (`LIB=all SCOPE=services,tools`) before tagging (either together on one local Wave 3 branch, or as two sequential `prepare-release.yml` PRs merged without tagging in between so `lib-bump` merges bullets into the same unreleased `VERSION`)! See [§3.4](#34-concrete-patterns-to-keep-changes-in-separate-prs).

---

### Scenario D — Auto-Sync After Dependabot or Feature PRs Without Bumps (`sync-changed`)

- **What PR 1 already landed on `main`:** Dependabot ([`.github/dependabot.yml`](../.github/dependabot.yml)) updated `go.mod`/`go.sum` without editing release files, or feature PRs intentionally deferred `VERSION`/`CHANGELOG.md` to avoid concurrent-PR merge conflicts and batch multiple merged PRs into one release.
- **Why you cannot tag `main` directly without PR 2:** [`.github/workflows/release-service.yml`](../.github/workflows/release-service.yml) (`evaluate_release_tag` & `prepare` job) and `make release-verify` reject a release if files under `services/<svc>` changed since `<svc>/v<VERSION>`, if `VERSION` wasn't bumped, or if `CHANGELOG.md` lacks the matching dated `## [X.Y.Z] - YYYY-MM-DD` heading.

```bash
# 1. Preview modules that differ from their current Git release tag
make release-prep MODE=sync-changed SCOPE=services DRY_RUN=1

# 2. On a dedicated branch, auto-extract go.mod dependency bumps into CHANGELOG.md & bump VERSION/README/Dockerfile
git checkout -b chore/sync-changed-services
make release-prep MODE=sync-changed SCOPE=services

# 3. Verify consistency & Go checks, open PR 2, and merge to main
make release-verify
make check
git add -A && git commit -m "chore(release): sync changed service versions and changelogs"
git push -u origin chore/sync-changed-services

# 4. After PR 2 merges to main: pull main, create missing tags & push 1-by-1
git checkout main && git pull --ff-only origin main
make tag-missing
make tag-push
```

> **Tip:** To avoid running `sync-changed` locally, merge the Dependabot or feature PRs into `main` first and dispatch [`.github/workflows/prepare-release.yml`](../.github/workflows/prepare-release.yml) with `mode=sync-changed` (see [§3](#3-how-githubworkflowsprepare-releaseyml-fits-into-the-workflow)).

---

## 2. How Multi-Wave `libs/*` Propagation Works

PrincessPink keeps a strictly acyclic library hierarchy:

```text
Layer 0 (leaf libs)      : libs/uuid, libs/config, libs/crypto
Layer 1 (uses Layer 0)   : libs/logging (config, uuid), libs/telemetry (config)
Layer 2 (uses Layers 0–1): libs/proto (config, logging, telemetry, uuid)
Layer 3 (consumers)      : tools/* (e.g. tools/refdata), services/* (50+ microservices in Phases 2–5)
```

Because CI builds every module standalone with `GOWORK=off` and rejects `replace` directives and pseudo-versions ([`ADR-0008`](architecture/ADR-0008-multi-module-makefile-build-automation.md), [`ADR-0009`](architecture/ADR-0009-github-actions-ci-cd.md)):

0. **First, always land and tag the changed `libs/*` module itself (PR 1):**
   Bump the changed library (`make release-prep MODE=bump MODULE=libs/<name>`), merge PR 1 to `main`, pull `main`, and run `make tag MODULE=libs/<name> && make tag-push MODULE=libs/<name>`. If no downstream consumer needs to adopt that release yet, **stop here**—no second PR is needed.

1. **Single-Hop Propagation (1 downstream `libs/*` layer, or straight to `Layer 3` `services,tools`):**
   - If **`Layer 2` (`libs/proto`) changed** or you are propagating **`Layer 0`/`Layer 1` directly to `Layer 3`** without updating intermediate `libs/*` yet: dispatch `.github/workflows/prepare-release.yml` (`mode=lib-bump`, `libs=libs/<changed>`, `scope=services,tools`)—or run locally on a dedicated branch—merge, and run `make tag-missing && make tag-push`. *(When skipping intermediate `libs/*` layers, `releaseprep` automatically prints an advisory warning listing which `libs/*` layer still pins an older version.)*
   - If **`Layer 1` (`libs/logging` or `libs/telemetry`) changed** and `Layer 2` (`libs/proto`) should adopt it first: dispatch `prepare-release.yml` (`mode=lib-bump`, explicit `libs=libs/logging`, `scope=libs`) → merge & tag `libs/proto` → then dispatch `prepare-release.yml` (`mode=lib-bump`, `libs=all`, `scope=services,tools`) → merge → `make tag-missing && make tag-push`.

2. **Multi-Layer `libs/*` Cascade (`Layer 0` → `Layer 1` → `Layer 2` → `Layer 3`):**
   Look at `libs/proto/go.mod`: **Layer 2 (`libs/proto`) directly requires both Layer 0 (`libs/config`, `libs/uuid`) and Layer 1 (`libs/logging`, `libs/telemetry`)**. Because `.github/workflows/prepare-release.yml` has **no `--layer` input** (and rejects `libs=all` with `scope=libs`), dispatching `scope=libs` right after a `Layer 0` change would edit Layer 1 and Layer 2 (`libs/proto`) in the **same PR** before Layer 1's new tags exist—leaving `libs/proto` pinning stale Layer 1 versions. Split a multi-layer cascade into sequential wave PRs instead:
   1. **Layer 1 PR:** Run `make release-prep ARGS="lib-bump --lib libs/config --scope libs --layer 1"` on a dedicated branch, verify (`make release-verify && make check`), merge to `main`, pull `main`, and run `make tag-missing SCOPE=libs && make tag-push`.
   2. **Layer 2 PR:** Run `make release-prep ARGS="lib-bump --lib libs/config,libs/logging,libs/telemetry --scope libs --layer 2"` locally—or now dispatch `prepare-release.yml` (`mode=lib-bump`, explicit `libs=libs/config,libs/logging,libs/telemetry`, `scope=libs`) once Layer 1 tags are pushed—merge to `main`, pull `main`, and run `make tag-missing SCOPE=libs && make tag-push`.
   3. **Layer 3 PR (`services/*` & `tools/*`):** Once all upstream `libs/*` tags are pushed to `origin`, **one single `lib-bump` run updates all affected `tools/*` (e.g., `tools/refdata`) and 50+ `services/*` in parallel** (`--jobs 4` by default) via `prepare-release.yml` (`mode=lib-bump`, `libs=all`, `scope=services,tools`) or locally on a dedicated branch. Merge PR, pull `main`, and run `make tag-missing && make tag-push`.

---

## 3. How `.github/workflows/prepare-release.yml` Fits Into the Workflow

### 3.1 Why `Makefile` Commands Alone Can End Up in One PR

Running `make release-prep` locally modifies files directly inside your active working tree. If you run `make release-prep` on the same branch where you made feature, library, Dependabot, or documentation edits—or if you run multiple `make release-prep` invocations locally (`libs/*`, `tools/*`, `services/*`, or repo-wide `go-upgrade` edits) without creating separate branches, merging to `main`, and tagging between steps—**all of those changes accumulate in one single PR**:

- **Mixing upstream changes and downstream bumps violates `GOWORK=off`:** In PR 1 (editing `libs/crypto`, for example), downstream services **cannot** run `go get github.com/ladrost/princesspink/libs/crypto@v0.1.5` yet because `libs/crypto/v0.1.5` does not exist on `origin` until PR 1 is merged and tagged (`ci.yml` rejects local `replace` directives and `v0.0.0-` pseudo-versions).
- **Combining unrelated waves or scopes creates oversized PRs:** Bundling Dependabot bumps, `libs/*` updates, `tools/*`, `services/*`, and Go toolchain prose updates into one branch slows code review and obscures which changes are hand-authored vs. mechanically generated.

[`.github/workflows/prepare-release.yml`](../.github/workflows/prepare-release.yml) (`Prepare Release`) solves this by acting as the **automated PR generator on `main` for downstream adoption, unreleased release metadata, or Go toolchain upgrades**: each dispatch creates its own isolated branch (`chore/prepare-release-<mode>-<run_id>-<attempt>`), runs `tools/releaseprep` + `make release-verify` + `make check` + `make doc` under `GOWORK=off`, and opens a **separate, dedicated PR** strictly for that preparation step—leaving upstream code PRs clean and leaving immutable Git tagging to maintainers locally after merge.

> **When a Second PR Is Not Needed:**
> - **A single-service PR that already includes its own bump** (`make release-prep MODE=bump SERVICE=<svc>`): merge PR 1, pull `main`, and run `make tag SERVICE=<svc> && make tag-push SERVICE=<svc>`.
> - **A standalone `libs/*` release with no downstream adoption yet** (`make release-prep MODE=bump MODULE=libs/<name>`): merge PR 1, pull `main`, and run `make tag MODULE=libs/<name> && make tag-push MODULE=libs/<name>`.

### 3.2 End-to-End Multi-PR Lifecycle

```text
  Path 1 (`lib-bump` / `sync-changed`):
    PR 1: Upstream Change (Code / libs/* / Dependabot)
       │  (for `libs/*`, bump its own VERSION via `MODE=bump MODULE=libs/<name>`)
       ▼
    ci.yml passes ──▶ Merge PR 1 to `main` ──▶ If `libs/*`: `make tag` + `make tag-push`
       │                                        (prepare-release.yml NEVER creates/pushes Git tags)
       ▼
  Path 2 (`go-upgrade` starts directly on `main` with no PR 1):
  GitHub Actions: `.github/workflows/prepare-release.yml` (dispatched on `main`)
     │  Step A: `dry_run=true`  ──▶ inspect Markdown table & warnings in Job Summary
     │  Step B: `dry_run=false` ──▶ runs `tools/releaseprep`, `make release-verify`,
     │                              `make check MODULE=...`, `make doc MODULE=...`
     │                          ──▶ pushes `chore/prepare-release-<mode>-<id>` & opens PR
     │  (Repeat wave per scope if cascading `scope=libs` -> merge & tag -> `scope=services,tools`)
     ▼
  Bot-Prepared Adoption / Metadata / Go-Upgrade PR
     │  ci.yml passes (Qodana, test-sim, test-integration, proto) ──▶ Review & Merge to `main`
     ▼
  Local Makefile (Maintainer): pull `main`, create & push missing release tags 1-by-1
     │  `make tag-missing && make tag-push`
     ▼
  GitHub Actions: `.github/workflows/release-service.yml` (triggered per `<service>/vX.Y.Z` tag)
     │  Verify ──▶ Multi-arch Linux OCI Build ──▶ Trivy HIGH/CRITICAL Gate ──▶ SBOM/Provenance ──▶ ACR Push
```

| Stage | Performed By | Where It Runs | What It Produces |
| :--- | :--- | :--- | :--- |
| **1. Upstream Code / Dependency Edits** *(skipped for `go-upgrade`)* | Developer or Dependabot ([`.github/dependabot.yml`](../.github/dependabot.yml)) | Feature PR (`Makefile` `make check`) | Clean PR 1 containing only the source, `libs/*`, or `go.mod` change |
| **2. Upstream Library Tagging** *(`libs/*` PRs only)* | Maintainer | Local terminal (`make tag`, `make tag-push`) | Immutable `libs/<name>/vX.Y.Z` tag on `origin` & `proxy.golang.org` |
| **3. Automated Release Preparation** | `Prepare Release` workflow ([`prepare-release.yml`](../.github/workflows/prepare-release.yml)) | GitHub Actions (`ubuntu-latest`, `GOWORK=off`) | Dedicated PR (`chore/prepare-release-...`) with `VERSION`, `CHANGELOG.md`, `README.md`, `go.mod`/`go.sum`, `Dockerfile`, and (for `go-upgrade`) workflow/linter baselines |
| **4. Full Workspace PR Gates** | `CI` workflow ([`ci.yml`](../.github/workflows/ci.yml)) | GitHub Actions (`pull_request` / `main`) | `go-check`, Qodana (`CheckDependencyLicenses`), `proto`, `refdata`, `test-sim`, `test-integration` |
| **5. Post-Merge Service/Tool Tagging** | Maintainer | Local terminal (`make tag-missing`, `make tag-push`) | Annotated tags pushed 1-by-1 (`libs/*` → `tools/*` → `services/*`, respecting GitHub's 3-tag limit) |
| **6. Container Build & ACR Publish** | `Release Service` workflow ([`release-service.yml`](../.github/workflows/release-service.yml)) | GitHub Actions (on `<service>/v*.*.*`) | Verified `linux/amd64` + `linux/arm64` `distroless/static` OCI image + Trivy + SBOM + Sigstore attestations |

### 3.3 Choosing `prepare-release.yml` vs. Local `Makefile` (`make release-prep`)

| Need | Use `.github/workflows/prepare-release.yml` | Use Local `Makefile` (`make release-prep`) |
| :--- | :--- | :--- |
| Keep mechanical release prep in a **separate PR** from upstream code/Dependabot PRs | **Preferred** — runs cleanly on `main` and opens its own PR | Possible only if you create a separate branch after merging & tagging PR 1 |
| Split **`libs`**, **`tools`**, and **`services`** into separate PRs | Dispatch once per `scope` (`libs`, `services`, `services,tools`) after each merge/tag | Run on separate branches per scope and open separate PRs |
| **Multi-layer `libs/*` cascade** (`Layer 0 → Layer 1 → Layer 2`) | Supports single-layer `scope=libs` only (**no `--layer` input**; rejects `libs=all` + `scope=libs`) | **Required** for `--scope libs --layer <N>` when 2+ `libs/*` layers sit downstream |
| **Go toolchain upgrade** (`go-upgrade`) when target Go isn't installed locally | **Preferred** — auto-installs `go_version` via `actions/setup-go` *(requires `RELEASE_PREP_TOKEN` with `Workflows: Read & Write` to push `.github/workflows/*.yml` edits)* | Requires local Go SDK install (or `--skip-tidy`), works with standard local Git push |
| **Single-module bump** or **per-service PRs** | Not exposed (`scope` targets all affected modules of that kind) | **Required** (`make release-prep MODE=bump SERVICE=<svc>` or `MODULE=libs/<name>`) |
| Advanced flags (`--skip-go-get`, `--goproxy direct`, `--go-mod-scope`, `--update-repo-files=false`, `--include-untagged`) | Not exposed | **Required** via `make release-prep ARGS="..."` |
| **Creating & pushing Git tags** | **Never** does tagging | **Always required** locally after PR merge (`make tag-missing && make tag-push`) |

### 3.4 Concrete Patterns to Keep Changes in Separate PRs

1. **Shared Library Release (`libs/*` → `tools/*` & `services/*`, Two-PR Workflow per [`docs/DEVELOPER_GUIDE.md` §10.3](DEVELOPER_GUIDE.md#103-github-actions-cicd-parity--independent-semver-releases)):**
   - **PR 1 (Local):** Implement the `libs/<name>` change, bump `libs/<name>/VERSION` + `CHANGELOG.md` + `README.md` (manually or with `make release-prep MODE=bump MODULE=libs/<name>`), run `GOWORK=off make check MODULE=libs/<name>`, and merge to `main`. Do **not** run downstream `lib-bump` here.
   - **Tag locally:** `git checkout main && git pull --ff-only origin main && make tag MODULE=libs/<name> && make tag-push MODULE=libs/<name>`.
   - **PR 2 (`prepare-release.yml`):** Dispatch `Prepare Release` on `main` with `mode=lib-bump`, `libs=libs/<name>`, `scope=services` (or `services,tools`—or dispatch separate `libs=libs/<name>` runs instead of `libs=all`, or target `SCOPE=tools` on a separate local branch, if you want smaller PRs). Review & merge PR 2.
   - **Tag services locally:** `git checkout main && git pull --ff-only origin main && make tag-missing && make tag-push` (triggers `release-service.yml`).

2. **Multi-Wave `libs/*` Cascade (`Layer 0` → `Layer 1` → `Layer 2` → `Layer 3`):**
   - Because `prepare-release.yml` does not take a `--layer` input—and because `mode=lib-bump` skips any library listed in `libs` (`libs=all` with `scope=libs` produces zero changes)—check `make release-plan` first:
     - If **one** `libs/*` layer needs the update: dispatch `prepare-release.yml` (`mode=lib-bump`, explicit `libs=libs/<changed>`, `scope=libs`) → merge PR → `make tag-missing SCOPE=libs && make tag-push` → dispatch `prepare-release.yml` (`mode=lib-bump`, `libs=all`, `scope=services`) → merge PR → `make tag-missing && make tag-push`.
     - If **two or more** `libs/*` layers need the update (e.g., `Layer 0` `libs/config` → `Layer 1` `libs/logging`/`libs/telemetry` → `Layer 2` `libs/proto`): run Layer 1 on its **own** branch locally (`make release-prep ARGS="lib-bump --lib libs/config --scope libs --layer 1"`, merge, `make tag-missing SCOPE=libs && make tag-push`), then run `prepare-release.yml` (`mode=lib-bump`, `libs=libs/config,libs/logging,libs/telemetry`, `scope=libs`) for Layer 2 (merge & tag), and finally dispatch `prepare-release.yml` (`mode=lib-bump`, `libs=all`, `scope=services,tools`) for Layer 3.

3. **Post-Dependabot or Post-Feature `VERSION`/`CHANGELOG.md` Sync (`sync-changed`):**
   - Let Dependabot ([`.github/dependabot.yml`](../.github/dependabot.yml)) or feature PRs modify `go.mod`/source files without hand-editing `VERSION` or `CHANGELOG.md` inside those PRs (avoiding mixed PRs like manual follow-up commits onto Dependabot branches).
   - Once merged to `main`, dispatch `prepare-release.yml` (`mode=sync-changed`, `scope=services`, or `scope=libs` first if a library like `libs/crypto` was updated by Dependabot—merge & tag `libs/*`, then run `lib-bump` for `services`!).
   - Merge the generated PR, pull `main`, and run `make tag-missing && make tag-push`.

4. **Go Toolchain Upgrades (`go-upgrade`):**
   - **Path B (same-minor security patch, e.g. `1.27.5` → `1.27.6`):** Dispatch `prepare-release.yml` (`mode=go-upgrade`, `go_version=1.27.6`, `scope=services`) directly from `main` (with `RELEASE_PREP_TOKEN` granted `Workflows: Read & Write` so `.github/workflows/*.yml` edits can push). All `go.mod` directives, workflows, templates, linter configs, `Dockerfile`s, and service releases land in one clean automated PR; handle any items listed under `ProseDocsToReview` ([`docs/GO_UPGRADE_CHECKLIST.md` §3.7](GO_UPGRADE_CHECKLIST.md#37-synchronize-documentation--issuepr-templates)) either in a small follow-up docs PR or via `branch-push` below.
   - **Path A (minor/major upgrade with tool-pin bumps or `libs/*` code updates):**
     1. First merge any `Makefile`/`.golangci.yml`/`qodana.yaml` tool-pin compatibility PR.
     2. Upgrade, merge, and tag `libs/*` layer-by-layer on dedicated wave branches (`Wave 0`: `go-upgrade --go-version 1.XX.0 --scope libs --go-mod-scope libs --layer 0`; `Wave 1` & `Wave 2`: `go-upgrade ... --layer <N> --update-repo-files=false` followed by `lib-bump --lib <upstream-libs> --scope libs --layer <N>` before tagging each wave).
     3. For **Wave 3 (`services` & `tools`)**, execute **both** `go-upgrade` (`SCOPE=services,tools`) and `lib-bump` (`LIB=all SCOPE=services,tools`) before tagging—either together on one local Wave 3 branch or as two sequential `prepare-release.yml` PRs (`mode=go-upgrade` merged untagged, then `mode=lib-bump` `libs=all`) followed by `make tag-missing && make tag-push`.
     4. Open a focused prose-doc PR if `ProseDocsToReview` items remain.

5. **When Automated PRs Need Manual Code Fixes or Docs (`output_mode: branch-push`):**
   - If a `lib-bump` or `go-upgrade` PR fails `make check` due to a downstream API change (dispatch with `run_checks=false` and `output_mode=branch-push`) or reports `ProseDocsToReview` files you want in the same PR:
     ```bash
     git fetch origin
     git checkout chore/prepare-release-<mode>-<run_id>-<attempt>
     # Apply manual API adaptations or docs/GO_UPGRADE_CHECKLIST.md §3.7 updates
     GOWORK=off make release-verify && GOWORK=off make check
     git add -A && git commit -m "chore(release): adapt downstream callers / prose docs"
     git push origin HEAD
     ```
   - Open the PR from that branch (or split selected modules into their own branches before opening PRs).

---

## 4. GitHub Actions Workflow Reference (`Prepare Release`)

You can run the exact same engine directly in GitHub without running anything locally until tagging:

1. Open **Actions → Prepare Release → Run workflow** ([`.github/workflows/prepare-release.yml`](../.github/workflows/prepare-release.yml)).
2. Choose inputs:
   - **`mode`**: `lib-bump`, `go-upgrade`, or `sync-changed`
   - **`libs`**: e.g. `libs/crypto`, `libs/crypto@0.1.5,libs/proto@0.2.3`, or `all` (for `lib-bump`; workflow validation rejects `libs=all` combined with `scope=libs`, so pass explicit upstream `libs/*` path(s) when `scope=libs`)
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

> **Note on Bot-Opened PRs, CI Triggers & Workflow File Edits (`RELEASE_PREP_TOKEN`):** GitHub does not automatically trigger `pull_request` CI workflows when a PR is opened with the default `GITHUB_TOKEN`, and GitHub also rejects `GITHUB_TOKEN` pushes that modify `.github/workflows/*.yml` (which happens in `mode=go-upgrade`). Configure repository secret **`RELEASE_PREP_TOKEN`** as a fine-grained PAT with **`Contents: Read & Write`**, **`Pull requests: Read & Write`**, and (for `mode=go-upgrade`) **`Workflows: Read & Write`**—or for `lib-bump`/`sync-changed` PRs opened with `GITHUB_TOKEN`, close/reopen the PR or push an empty commit (`git commit --allow-empty -m "chore: trigger CI" && git push`).

---

## 5. Complete Command & Target Reference

### `Makefile` Targets

| Command | Purpose | Key Variables |
| :--- | :--- | :--- |
| `make release-plan` | Inspect workspace DAG, tag status (`TAGGED` / `MODIFIED_SINCE_TAG` / `UNRELEASED`), and outdated `libs/*` pins | `ARGS="--format json"` |
| `make release-prep` | Run `releaseprep` in `lib-bump`, `go-upgrade`, `sync-changed`, `bump`, or `tag-plan` mode | `MODE=`, `LIB=`, `TARGET_GO=` *(or CLI `GO_VERSION=`)*, `MODULE=`, `SERVICE=`, `SCOPE=`, `BUMP=`, `NOTE=`, `ISSUE=`, `DRY_RUN=1`, `ARGS=` |
| `make release-verify` | Verify `VERSION`, `go.mod`, `README.md`, `CHANGELOG.md`, and Linux `Dockerfile` consistency | `ARGS="--strict"` or `ARGS="--format json"` |
| `make tag-missing` | Batch-create annotated Git tags for every module whose `VERSION` + dated `CHANGELOG.md` entry is not yet tagged | `SCOPE=all\|libs\|tools\|services` *(single keyword)*, `MODULE=`, `SERVICE=`, `REMOTE=origin`, `DRY_RUN=1`, `ALLOW_DIRTY=1` |
| `make tag-push` | Push local tags **one-by-one** (`libs/*` → `tools/*` → `services/*`) so GitHub never drops tag triggers (>3 tags per push) | `REMOTE=origin`, `MODULE=`, `SERVICE=`, `DRY_RUN=1` |

### `releaseprep` Subcommands & Flags

Invoke directly via `make release-prep ARGS="..."` or `(cd tools/releaseprep && GOWORK=off go run ./cmd/releaseprep <subcommand> --root ../.. [flags])`:

- **`plan`**: `--root`, `--repo-url`, `--format text|json`
- **`lib-bump`**: `--lib <path[@ver]>` *(repeatable or comma-separated)*, `--all-libs`, `--scope services|tools|libs|services,tools|all`, `--layer <N>`, `--direct-only`, `--skip-go-get`, `--goproxy <url>`, plus common flags
- **`go-upgrade`**: `--go-version <X.Y.Z>`, `--toolchain none|goX.Y.Z`, `--scope services|tools|libs|services,tools|all|none`, `--go-mod-scope`, `--layer <N>`, `--docker-distro <suffix>`, `--update-repo-files=true|false`, `--skip-tidy`, plus common flags
- **`sync-changed`**: `--scope services|tools|libs|services,tools|all`, `--include-untagged`, plus common flags
- **`bump`**: `--module <path|name>` *(repeatable or comma-separated)*, plus common flags
- **`verify`**: `--root`, `--repo-url`, `--strict`, `--allow-unreleased`, `--format text|json`
- **`tag-plan`**: `--root`, `--scope`, `--include-tagged`, `--format commands|tags|json`
- **`version`**: Print embedded version, Git commit, and build timestamp

**Common mutating flags:** `--root`, `--date YYYY-MM-DD`, `--repo-url`, `--bump patch|minor|major`, `--section Changed|Added|Fixed|Security`, `--note "<bullet>"`, `--issue "#123"`, `--jobs 4`, `--force-bump`, `--dry-run`, `--format text|markdown|json`, `--report-file <path>`, `--summary-file <path>`.

---

## 6. Safety Guarantees & Troubleshooting

- **Strict `os.Root` Path Confinement:** All file edits stay inside `--root` using Go's `os.Root` and atomic temp-file + `fsync` + `rename` writes.
- **GitHub's 3-Tag-Per-Push Limit:** GitHub silently drops `push`/`create` workflow events when more than 3 tags are pushed in a single `git push`. **`make tag-push` always pushes 1 tag per `git push`**. If someone ever ran `git push --tags` manually and `release-service.yml` missed services, recover on `main` via **Actions → Release Service → Run workflow (`service=tagged`, `publish_tagged=true`)**.
- **`go get` fails because the new `libs/*` tag isn't on the proxy yet:**
  Ensure the library tag was pushed to `origin` (`make tag-push MODULE=libs/<name>`). If updating before Go's public proxy indexes a private mirror, pass `--goproxy direct` (or run metadata-only updates with `--skip-go-get` if `go.mod` was already updated).
- **`go mod tidy` fails during `go-upgrade` before the new Go binary is installed locally:**
  Pass `--skip-tidy` locally (or run via `.github/workflows/prepare-release.yml`, which automatically installs the target `go_version` via `actions/setup-go` before running `releaseprep`!).
- **`prepare-release.yml` fails pushing `.github/workflows/*.yml` in `mode=go-upgrade`:**
  GitHub's default `GITHUB_TOKEN` cannot push commits that touch `.github/workflows/`. Configure `secrets.RELEASE_PREP_TOKEN` with `Contents`, `Pull requests`, and `Workflows` (`Read & Write`), or run `make release-prep MODE=go-upgrade TARGET_GO=...` locally.
- **`lib-bump` with `libs=all` and `scope=libs` produces zero changes (or fails workflow input validation):**
  `--all-libs` marks every `libs/*` module as an upstream target and therefore skips all `libs/*` targets. Pass explicit upstream `--lib <path>` values (and `--layer <N>` locally when 2+ downstream `libs/*` layers are affected).
- **Immutable Tags:** Published `libs/*` tags in `sum.golang.org` and `<service>/v*` tags are permanently immutable—never delete or force-move a published tag; always bump `VERSION` forward.
