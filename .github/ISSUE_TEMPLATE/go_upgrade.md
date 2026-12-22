---
name: Go Toolchain Upgrade
about: Track a scheduled (February / August) or out-of-band security Go toolchain upgrade
title: '[Chore]: Upgrade Go toolchain to Go 1.XX.Y'
labels: ''
assignees: ''
---

<!--
Use this template for semi-annual February/August Go major/minor upgrades and
urgent out-of-band Go security point releases, following:
- docs/GO_UPGRADE_CHECKLIST.md
- docs/DEVELOPER_GUIDE.md §2.4
- ADR-0011 (Go only), ADR-0023 (Linux binaries only), ADR-0024 (PQ stdlib crypto)
-->

## Release Metadata

- **Target Go Version:** `1.XX.Y` *(previous baseline: `1.27.5`)*
- **Release Type:** <!-- Scheduled February GA / Scheduled August GA / Out-of-Band Security Point Release -->
- **Upstream Release Notes:** `https://go.dev/doc/go1.XX` / `https://go.dev/doc/devel/release`
- **Canonical Checklist:** [`docs/GO_UPGRADE_CHECKLIST.md`](https://github.com/ladrost/princesspink/blob/main/docs/GO_UPGRADE_CHECKLIST.md)

## Pre-Flight Compatibility Review

- [ ] Reviewed upstream Go release notes for `stdlib` security/breaking changes (`net/http`, `encoding/json`, `crypto/x509`, `os.Root`).
- [ ] Reviewed `crypto/mlkem`, `crypto/mldsa`, `crypto/hpke`, `crypto/tls`, `GODEBUG`, and `cmd/go` SumDB changes (`ADR-0024`).
- [ ] Confirmed Linux `-race` detector and `math/rand/v2` `ChaCha8.Uint64()` determinism (`make test-sim`).
- [ ] Confirmed upstream tool compatibility (`golangci-lint` v2, `gosec`, `govulncheck`, `buf`, JetBrains Qodana `qodana-go`, GitHub CodeQL Go extractor) and `golang:1.XX.Y-trixie` multi-arch (`linux/amd64`, `linux/arm64`) availability.

## Upgrade Tasks

- [ ] **Standalone Modules (`GOWORK=off`):** Updated `go` (and `toolchain` if staged) directives across all `libs/*/go.mod` and `services/*/go.mod`, with zero committed `replace` directives or `v0.0.0-` internal pseudo-versions.
- [ ] **Topological `libs/*` SemVer Releases *(if Path A)*:** Tagged & pushed immutable Go submodule tags in order (`Layer 0: uuid, config, crypto` → `Layer 1: logging, telemetry` → `Layer 2: proto` → `services/*`) via `make tag MODULE=libs/<name>`.
- [ ] **Linux Dockerfiles:** Updated `FROM --platform=$BUILDPLATFORM golang:1.XX.Y-trixie AS builder` across every `services/*/Dockerfile` and verified `distroless/static-debian13:nonroot` digests.
- [ ] **Tooling Configs:** Updated `Makefile` (`GOIMPORTS_VERSION`, `GOLANGCI_LINT_VERSION`, `GOSEC_VERSION`, `GOVULNCHECK_VERSION`, `BUF_VERSION`, `QODANA_VERSION`), `.golangci.yml`, and `qodana.yaml`.
- [ ] **GitHub Actions:** Updated `GO_VERSION` and verified `actions/setup-go`, `JetBrains/qodana-action`, `codeql-action`, and `trivy-action` across `.github/workflows/{ci,release-service,security}.yml`.
- [ ] **Documentation & Templates:** Synchronized `docs/GO_UPGRADE_CHECKLIST.md`, `docs/DEVELOPER_GUIDE.md`, `docs/SETUP.md`, `README.md`, `CHANGELOG.md` (adding an `[Unreleased]` entry for the Go upgrade while leaving past milestones intact), `AGENTS.md`, `CONTRIBUTING.md`, `SECURITY.md`, issue/PR templates, and `libs/*` / `services/*` READMEs.

## Verification Gates (Linux-Only, `GOWORK=off`)

- [ ] Targeted `ADR-0024` PQ crypto tests (`crypto/mlkem`, `crypto/mldsa`, `crypto/hpke`, `crypto/tls`) pass with `-race`.
- [ ] `make versions` passes with zero pseudo-versions or `replace` directives.
- [ ] `GOWORK=off make check` and `GOWORK=off make doc` pass across all modules.
- [ ] `make qodana` passes cleanly with `failThreshold: 0` and License Audit green.
- [ ] `make proto-lint`, `make proto-breaking`, and `make proto-gen-check` pass.
- [ ] `GOWORK=off make test-sim` and `GOWORK=off make test-integration` pass.
- [ ] `GOWORK=off make build`, `make docker-build`, and `make docker-scan` pass (`linux/amd64` + `linux/arm64`, zero `HIGH`/`CRITICAL` CVEs).
- [ ] Post-merge CI checks green across `.github/workflows/ci.yml`, `security.yml` (`workflow_dispatch`), and `release-service.yml` (`workflow_dispatch` dry-run).
