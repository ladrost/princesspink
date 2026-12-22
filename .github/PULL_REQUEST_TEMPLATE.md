<!--
Thank you for contributing to PrincessPink!
Please review CONTRIBUTING.md and AGENTS.md before marking this pull request ready for review:
- https://github.com/ladrost/princesspink/blob/main/CONTRIBUTING.md
- https://github.com/ladrost/princesspink/blob/main/AGENTS.md
Keep PRs focused on a single logical change and do NOT create release Git tags (`<service>/v<VERSION>`) in feature PRs.
-->

## Summary

<!-- Explain what this pull request changes and why. -->

## Related Issues & Documentation

<!-- Link related issues using GitHub closing keywords (e.g., `Closes #42`, `Fixes #42`, `Refs #42`) and any relevant ADRs or docs/Concept.md sections. -->

- Related Issue(s): <!-- e.g., Closes # -->
- Related ADR(s) / Docs: <!-- e.g., ADR-0010, docs/Concept.md §4.2 -->

## Type of Change

<!-- Mark all that apply with `[x]`. -->

- [ ] Bug fix (non-breaking change that fixes an issue)
- [ ] New feature, microservice, or scientific simulation model
- [ ] Refactoring or performance improvement (no behavior change)
- [ ] Protobuf / API / database schema change
- [ ] Documentation or Architecture Decision Record (ADR)
- [ ] Build tooling (`Makefile`), CI/CD, or infrastructure / AKS manifest change
- [ ] Breaking change (requires coordination, migration notes, or `v2` contract)

## Affected Modules & Services

<!-- List the modules, services, or areas modified (e.g., `libs/logging`, `services/user-admin`, `Makefile`, `docs/`). -->

- <!-- e.g., `libs/logging`, `services/user-admin`, `docs/` -->

## Testing & Verification

<!-- Describe how you verified these changes, including new or updated tests and exact commands run. -->

- [ ] `GOWORK=off make check` (`fmt-check`, `goimports-check`, `vet`, `lint` with root `.golangci.yml`, `gosec`, `test-gate` [`test-cover` 70%–90% on `services/*`, `test-race` on `libs/*` & `tools/*`] including `Example*` tests, `vuln`) — or scoped `GOWORK=off make check MODULE=<path>` / `SERVICE=<name>`
- [ ] `make doc` (verified rendered Go package documentation and executable examples, if Go modules changed)
- [ ] `make test-sim` (deterministic fixed-seed `//go:build simulation` tests, if applicable)
- [ ] `make test-integration` (Testcontainers PostgreSQL 19+ / NATS JetStream, if applicable)
- [ ] `make proto-lint`, `make proto-breaking`, `make proto-gen`, and `make proto-gen-check` (if `.proto` files changed)
- [ ] `make qodana` (JetBrains Qodana Go static analysis, if available)
- [ ] `make docker-build` and `make docker-scan` (if Dockerfiles or service builds changed)
- [ ] N/A — documentation-only or non-code change

**Verification Notes:**

<!-- Summarize test scenarios covered, edge cases verified, or benchmark results if applicable. -->

## Review & Compliance Checklist

<!-- Confirm all applicable items before requesting review. -->

- [ ] **Content & Safety Policy:** All changes strictly uphold PrincessPink's **zero-violence, zero-nudity** policy (no combat, gore, explicit content, or unmoderated image uploads) and the [Code of Conduct](https://github.com/ladrost/princesspink/blob/main/CODE_OF_CONDUCT.md).
- [ ] **Go, Linux-Only Binaries & Shared Libraries:** Code follows idiomatic Go 1.27.5+ (`GOOS=linux`, `CGO_ENABLED=0`) standards targeting **Linux binaries only** across Dev, Test, and Prod ([ADR-0023](https://github.com/ladrost/princesspink/blob/main/docs/architecture/ADR-0023-linux-binaries-only-for-dev-test-and-prod.md) — zero Windows/macOS builds, CI runners, release binaries, or `*_windows.go`/`*_darwin.go` shims) and uses mandatory `libs/` packages (`logging`, `telemetry`, `proto`, `config`, `uuid`, `crypto`) where applicable—no PII/secrets in logs, no unbounded IDs as Prometheus labels, and no hardcoded biological magic constants.
- [ ] **Source Code Documentation ([ADR-0014](https://github.com/ladrost/princesspink/blob/main/docs/architecture/ADR-0014-compulsory-go-and-open-source-source-code-documentation.md)):** Every authored Go file has an `SPDX-License-Identifier: BSD-3-Clause` header; every package has a canonical `doc.go` / `// Package <name>` comment; all exported symbols (and non-obvious units, bounds, concurrency, and error semantics) have complete-sentence Go doc comments; `libs/` packages include runnable `Example*` tests with `// Output:`; every `libs/*` and `services/*` module maintains `VERSION`, `README.md`, and `CHANGELOG.md` aligned with [`docs/templates/`](https://github.com/ladrost/princesspink/blob/main/docs/templates/README.md); `.proto` (`COMMENTS`), OpenAPI, and SQL comments (including `ADR-0024` encryption tiers) are updated; and inline comments explain *why* without commented-out code, source-code `TODO`/`FIXME` comments (edit future tasks in [`docs/ROADMAP.md`](https://github.com/ladrost/princesspink/blob/main/docs/ROADMAP.md) instead), or redundant syntax narration.
- [ ] **Domain, Quantum-Safe Security & Cloud Invariants:** Changes respect immutable character identity/life history (`REPLAY_IMMUTABLE`), deterministic seeded PRNGs, parameterized SQL (`pgx/v5`), defense-in-depth RBAC/group ownership checks, validated canonical UUIDv7 SQLite paths, private per-namespace subnet isolation with end-to-end **Post-Quantum Hybrid TLS 1.3 / mTLS** and **Disk + Column-/Field-Level AEAD Encryption** across PostgreSQL 19+ and SQLite ([ADR-0001](https://github.com/ladrost/princesspink/blob/main/docs/architecture/ADR-0001-minimum-postgresql-version.md), [ADR-0012](https://github.com/ladrost/princesspink/blob/main/docs/architecture/ADR-0012-private-subnet-isolation-and-encrypted-cloud-communication.md), [ADR-0024](https://github.com/ladrost/princesspink/blob/main/docs/architecture/ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md)), and WebSocket classification ([ADR-0022](https://github.com/ladrost/princesspink/blob/main/docs/architecture/ADR-0022-websocket-website-ui-counterparts-and-internal-data-transfer.md)).
- [ ] **Contracts & Module Hygiene:** Regenerated files under `libs/proto/gen/go/` are committed (if `.proto` changed), standalone `go.mod`/`go.sum` files pass `GOWORK=off` without internal pseudo-versions, `VERSION`, `README.md`, and `CHANGELOG.md` are present and valid on all `libs/*` and `services/*` modules (gitignored local `go.work` is not committed), and no release tags (`<service>/v<VERSION>`) were created.
- [ ] **Test & Linter Integrity:** Proportional unit, edge-case, simulation, or integration tests are added/updated; no failing tests are skipped or weakened; no bare or unjustified `//nolint`, `//revive:disable`, or `//noinspection` directives were introduced.
- [ ] **Documentation & Clean Tree:** `docs/Concept.md`, relevant ADRs under `docs/architecture/`, or module/service `README.md` & `CHANGELOG.md` are updated if architecture, behavior, contracts, or workflows changed; root [`CHANGELOG.md`](https://github.com/ladrost/princesspink/blob/main/CHANGELOG.md) is **not** modified for single-module or Dependabot PRs (updated only on Phase/Wave sign-offs, accepted ADRs, Go toolchain upgrades, or cross-cutting root `Makefile`/CI/Compose/`refdata` changes); no secrets, `.env` files, `bin/`, or `.coverage/` artifacts are committed.
- [ ] **AI-Assisted Contributions (if applicable):** If AI coding tools were used, every line of generated code, source comments/docstrings ([ADR-0014](https://github.com/ladrost/princesspink/blob/main/docs/architecture/ADR-0014-compulsory-go-and-open-source-source-code-documentation.md)), tests, and documentation was personally reviewed and verified against [`AGENTS.md`](https://github.com/ladrost/princesspink/blob/main/AGENTS.md) and the project's ADRs (confirming accurate Go docs and zero low-signal AI comment bloat).

## Additional Notes for Reviewers

<!-- Optional: highlight design trade-offs, migration/deployment steps, or areas where you would like specific reviewer feedback. -->
