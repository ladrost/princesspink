# `libs/<name>` — <Short Descriptive Title>

- **Module Path:** `github.com/ladrost/princesspink/libs/<name>`
- **Module Version:** [`VERSION`](VERSION) (`0.1.0`, Go module tag format `libs/<name>/v<VERSION>`)
- **Changelog:** [`CHANGELOG.md`](CHANGELOG.md)
- **Go Baseline:** Go 1.27.5+ (standalone Go module verified with `GOWORK=off` in CI; optional local gitignored `go.work`; Linux-only per [`ADR-0023`](../../docs/architecture/ADR-0023-linux-binaries-only-for-dev-test-and-prod.md))
- **License:** [BSD-3-Clause](LICENSE)
- **Governing Specifications:** [`docs/Concept.md`](../../docs/Concept.md), [`ADR-0014`](../../docs/architecture/ADR-0014-compulsory-go-and-open-source-source-code-documentation.md) *(add library-specific ADRs & specs)*

---

## Purpose & Bounded Responsibility

<!-- Explain the horizontal platform capability provided by libs/<name> and confirm it contains zero service-specific domain logic, SQL queries, or biological constants. -->

### Packages in This Module

| Package | Import Path | Responsibility |
| :--- | :--- | :--- |
| **`<name>`** | `github.com/ladrost/princesspink/libs/<name>` | <Core exported API, error types, and runnable Example* doc coverage.> |
| **`<subpkg>`** | `github.com/ladrost/princesspink/libs/<name>/<subpkg>` | <Optional transport/test adapter keeping unused dependencies out of unrelated binaries.> |

---

## Security & Contract Rules

<!-- Document security boundaries, redaction guarantees, fail-fast cloud rules, or contract evolution invariants enforced by this library. -->

---

## Owned Schemas, Interfaces & Configuration

- **PostgreSQL Schemas / SQLite Artifacts Owned:** None (pure shared platform library). <!-- Note any persistence adapters or wire formats provided. -->
- **Network / RPC / WebSocket / NATS Interfaces:** None (in-process Go library only). <!-- Or document shared transport adapters / Protobuf contracts. -->
- **Operational Configuration (`libs/config`) Keys Consumed:** <!-- List consumed env vars/blocks or `None`. -->

---

## Local Verification Commands

Run all Linux-only quality gates from the repository root (`GOOS=linux` enforced by root [`Makefile`](../../Makefile)):

```bash
# Full CI quality gate for libs/<name> (fmt-check, goimports-check, vet, lint, gosec, test-race, vuln)
GOWORK=off make check MODULE=libs/<name>

# Render package documentation and verified executable examples
GOWORK=off make doc MODULE=libs/<name>

# Run race-enabled unit and example tests
GOWORK=off make test-race MODULE=libs/<name>

# Verify SemVer discovery and VERSION hygiene
make versions

# Run JetBrains Qodana Go static analysis (when qodana CLI is installed)
make qodana MODULE=libs/<name>
```
