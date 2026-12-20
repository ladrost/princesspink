# `tools/releaseprep` — Multi-Module Release Preparation & Verification CLI

- **Module Path:** `github.com/ladrost/princesspink/tools/releaseprep`
- **Module Version:** [`VERSION`](VERSION) (`0.1.0`, release tag format `tools/releaseprep/v<VERSION>`)
- **Changelog:** [`CHANGELOG.md`](CHANGELOG.md)
- **Go Baseline:** Go 1.27.5+ (standalone Go module verified with `GOWORK=off`; zero third-party dependencies; Linux-only static `GOOS=linux` `CGO_ENABLED=0` binaries per [`ADR-0011`](../../docs/architecture/ADR-0011-go-as-sole-programming-language.md) & [`ADR-0023`](../../docs/architecture/ADR-0023-linux-binaries-only-for-dev-test-and-prod.md))
- **License:** [BSD-3-Clause](LICENSE)
- **Governing Specifications:** [`docs/RELEASE_AUTOMATION.md`](../../docs/RELEASE_AUTOMATION.md), [`docs/GO_UPGRADE_CHECKLIST.md`](../../docs/GO_UPGRADE_CHECKLIST.md), [`docs/DEVELOPER_GUIDE.md`](../../docs/DEVELOPER_GUIDE.md) (§10.3), [`ADR-0008`](../../docs/architecture/ADR-0008-multi-module-makefile-build-automation.md), [`ADR-0009`](../../docs/architecture/ADR-0009-github-actions-ci-cd.md), [`ADR-0011`](../../docs/architecture/ADR-0011-go-as-sole-programming-language.md), [`ADR-0014`](../../docs/architecture/ADR-0014-compulsory-go-and-open-source-source-code-documentation.md), [`ADR-0023`](../../docs/architecture/ADR-0023-linux-binaries-only-for-dev-test-and-prod.md)

---

## Purpose & Bounded Responsibility

`tools/releaseprep` automates bulk release preparation across PrincessPink's 50+ Phase 2–4 microservices, shared `libs/*` libraries, and `tools/*` utilities using pure Go stdlib with zero third-party dependencies and [`os.Root`](https://pkg.go.dev/os#Root) repository path confinement:

1. **Topological Workspace Inspection (`plan`, `tag-plan`):** Dynamically discovers every standalone `libs/*`, `tools/*`, and `services/*` `go.mod`, computes dependency wave layers via Kahn's algorithm, checks Git tag status (`TAGGED`, `MODIFIED_SINCE_TAG`, `UNRELEASED`), flags outdated internal `libs/*` pins, and prints ordered release-tag commands.
2. **Library Update Propagation (`lib-bump`):** Finds all modules affected by one, multiple, or all `libs/*` updates, runs `GOWORK=off go get` + `go mod tidy` in bounded parallel workers, bumps `VERSION`, updates `README.md` version lines, inserts dated Keep a Changelog 1.1.0 entries and compare links in `CHANGELOG.md` (promoting any `## [Unreleased]` items without double-bumping already-untagged versions), and synchronizes `Dockerfile` `ARG SERVICE_VERSION`.
3. **Go Toolchain Baseline Upgrades (`go-upgrade`):** Atomically upgrades `go`/`toolchain` directives across `go.mod` files, updates `services/*/Dockerfile` `golang:<ver>-<distro>` builder tags and `ARG SERVICE_VERSION`, updates `.github/workflows/*.yml`, `docs/templates/*-README.md`, `.golangci.yml`, and `qodana.yaml`, updates `Go Baseline` lines in module `README.md` files, bumps `VERSION` + `CHANGELOG.md` for target services/modules, and reports prose docs needing manual review per [`docs/GO_UPGRADE_CHECKLIST.md`](../../docs/GO_UPGRADE_CHECKLIST.md).
4. **Git-Diff Auto-Sync & Explicit Bumps (`sync-changed`, `bump`):** Detects modules modified since their last `<tag>` (such as bulk Dependabot dependency bumps) and extracts `go.mod` upgrade bullets into `CHANGELOG.md`, or prepares an explicit list of modules in one command.
5. **Consistency Verification (`verify`):** Audits single-line `VERSION`, absence of `replace` or internal pseudo-versions, `README.md` synchronization, dated `CHANGELOG.md` sections, and Linux-only `distroless/static` Dockerfiles.

---

## Owned Schemas, Interfaces & Configuration

- **PostgreSQL Schemas / SQLite Artifacts Owned:** None (developer & CI/CD build/release tooling only).
- **Network / RPC / WebSocket / NATS Interfaces:** None (invokes `go` with `GOWORK=off` and `git` directly via `os/exec` with no shell).
- **Operational Configuration Keys:** None (`libs/config` not required for build-time CLI tooling).

---

## Local Verification Commands

```bash
# Full CI quality gate for tools/releaseprep
make check MODULE=tools/releaseprep

# Render package documentation and runnable examples
make doc MODULE=tools/releaseprep

# Inspect workspace dependency graph and tag status
make release-plan

# Preview or run a libs/* cascade across affected microservices
make release-prep MODE=lib-bump LIB=libs/crypto DRY_RUN=1

# Verify VERSION / README.md / CHANGELOG.md / Dockerfile consistency
make release-verify

# Full usage manual
cat docs/RELEASE_AUTOMATION.md
```
