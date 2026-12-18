# `services/website-service` — Built-In Pure-Go Static Website & Portal Snapshots

[![License: BSD-3-Clause](https://img.shields.io/badge/License-BSD_3--Clause-blue.svg)](../../LICENSE)

> **Module Path:** `github.com/ladrost/princesspink/services/website-service`
> **Current Version:** `0.1.3` (see [`VERSION`](VERSION))
> **Bounded Context:** Static Website, Legal Disclosures, Custom RBAC Pages & `/portal/*` Snapshots ([`docs/domain/data-models.md` §5.2](../../docs/domain/data-models.md#52-bounded-context-2--built-in-static-website--public-results-website))
> **Kubernetes Namespace / Private Subnet:** `website` / `snet-website` (Always-On Tier 0)

---

## 1. Purpose & Responsibility

`website-service` implements PrincessPink's pure-Go static website and portal snapshot backend (zero third-party CMS tools; [ADR-0011](../../docs/architecture/ADR-0011-go-as-sole-programming-language.md), [ADR-0013](../../docs/architecture/ADR-0013-static-website-service-and-public-results-presentation.md)):

- **Strict 6-Page Public Allow-List Enforcement:** Serves only the three protected public system webpages (`LANDING_PAGE` `/`, `IMPRINT` `/imprint`, `PRIVACY_POLICY` `/privacy`) over `GetPublicSystemPage` with strong ETags and deterministic SHA-384 integrity digests (`content_sha384`).
- **RBAC-Gated Custom Static Pages (`/pages/:slug`):** Enforces login, `CUSTOM_STATIC` `access_scope = 'AUTHENTICATED_RBAC'`, and `website.page_allowed_roles` checks (including initial `/pages/methodology` linking [`docs/BIOLOGY_SCIENTIST_GUIDE.md`](../../docs/BIOLOGY_SCIENTIST_GUIDE.md)).
- **MFA-Verified `SYSTEM_ADMIN` Editorial Workflow:** Synchronously authorizes every create, draft, preview, publish, rollback, and unpublish call against `user-admin.AuthorizationService`, compiles Markdown in pure Go (`goldmark`), applies strict HTML allow-list sanitization (`bluemonday`), enforces PrincessPink's zero-violence/zero-nudity/zero-arbitrary-image-upload rules, and preserves immutable `PUBLISHED` revisions.
- **PostgreSQL 19+ Protected System Locks:** Enforces via generated columns, `CHECK` constraints, and database triggers that non-system `CUSTOM_STATIC` pages can never become `PUBLIC`, `PUBLIC` pages always carry an empty `showcase_config`, and protected system pages can never be deleted or unpublished.
- **Buffered `/portal/*` Snapshots & Eco Modus Graceful Degradation:** Buffers encrypted, non-PII summaries in `website.service_result_snapshots` with bounded `errgroup` refreshes and stale cache fallback when sleeping Eco Modus tiers are inactive ([ADR-0018](../../docs/architecture/ADR-0018-eco-modus-on-demand-microservice-activation.md)).
- **Quantum-Safe Encryption & EU GDPR Compliance:** Encrypts Markdown/HTML/change summaries, portal payloads, Tier 3 `_ppenc` JSONB notes, and transactional outbox payloads using an isolated `WEBSITE_KEK_FILE` + `website.encryption_keys` DEK ring ([ADR-0024](../../docs/architecture/ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md)), serves `CollectUserDataExport` for Art. 15/20 exports, and consumes `user.gdpr.erasure.completed` events on `USERS_GOVERNANCE` to submit Art. 19 acknowledgments ([ADR-0025](../../docs/architecture/ADR-0025-eu-gdpr-compliance-and-user-data-subject-rights.md)).

---

## 2. Subcommands

- `website-service serve` — Runs the Post-Quantum Hybrid mTLS gRPC server, `/healthz` `/readyz` `/metrics` admin HTTP server, transactional outbox relay (`WEBSITE_EVENTS`), and durable GDPR erasure consumer (`USERS_GOVERNANCE`).
- `website-service migrate` — Verifies PostgreSQL 19+ baseline (`server_version_num >= 190000`, `data_checksums = on`, `io_method <> io_uring`, native `uuidv7()`), applies embedded SQL migrations idempotently under an advisory lock, and initializes `website.encryption_keys`.
- `website-service bootstrap` — Idempotently seeds `/`, `/imprint`, `/privacy`, and `/pages/methodology` (`ON CONFLICT DO SELECT` / `ON CONFLICT DO NOTHING`) without overwriting existing operator content.
- `website-service healthcheck` — Probes `http://127.0.0.1:<port>/readyz` for shell-less `distroless/static` container healthchecks.
- `website-service version` — Prints embedded SemVer build metadata.

---

## 3. Owned Schema & Interfaces

- **PostgreSQL 19+ Schema (`website.*` — 9 tables):** `website.schema_migrations`, `website.encryption_keys`, `website.pages`, `website.page_allowed_roles`, `website.page_revisions`, `website.page_publications`, `website.service_result_snapshots`, `website.snapshot_required_roles`, `website.outbox_events`.
- **gRPC Service:** `princesspink.website.v1.WebsiteService` (`libs/proto/princesspink/website/v1/website.proto`).
- **Outbound gRPC Clients:** `user-admin` (`AuthorizationService`, `GdprService`) and optional `chat-world-registry` (`ChatWorldRegistryService`).
- **NATS JetStream Stream:** `WEBSITE_EVENTS` (`website.page.published`, `website.page.rolled_back`, `website.service_results.refreshed`) and consumer on `USERS_GOVERNANCE` (`user.gdpr.erasure.completed`).

---

## 4. Configuration (`libs/config`)

- `SERVICE_NAME`, `SERVICE_NAMESPACE`, `ENVIRONMENT`, `GRPC_ADDR`, `METRICS_ADDR`, `SHUTDOWN_TIMEOUT`
- `DB_HOST`, `DB_PORT`, `DB_NAME`, `DB_USER`, `DB_PASSWORD` / `DB_PASSWORD_FILE` (`website_migrator` for `migrate`; `website_app` for `bootstrap` and `serve`)
- `WEBSITE_KEK_FILE` / `WEBSITE_KEK` (isolated 256-bit+ Root KEK for `website.*`)
- `WEBSITE_AEAD_ALGORITHM`, `TLS_PQ_REQUIRED`, `NATS_URL`, `USER_ADMIN_GRPC_TARGET`, `REQUIRE_ADMIN_MFA`
- `OUTBOX_STREAM_NAME`, `OUTBOX_POLL_INTERVAL`, `OUTBOX_BATCH_SIZE`, `WEBSITE_PORTAL_SNAPSHOT_TTL`, `WEBSITE_PORTAL_REFRESH_TIMEOUT`, `WEBSITE_GDPR_CONSUMER_ENABLED`

---

## 5. Local Verification Commands

```bash
make check SERVICE=website-service
make test-integration SERVICE=website-service
make doc SERVICE=website-service
make qodana SERVICE=website-service
make docker-build SERVICE=website-service
make docker-scan SERVICE=website-service
```

---

## 6. Governing Specifications

- [ADR-0001](../../docs/architecture/ADR-0001-minimum-postgresql-version.md) — Minimum PostgreSQL 19+ baseline
- [ADR-0011](../../docs/architecture/ADR-0011-go-as-sole-programming-language.md) — Go as the sole programming language
- [ADR-0012](../../docs/architecture/ADR-0012-private-subnet-isolation-and-encrypted-cloud-communication.md) — Private subnet isolation & Post-Quantum Hybrid TLS 1.3
- [ADR-0013](../../docs/architecture/ADR-0013-static-website-service-and-public-results-presentation.md) — Built-in static website service & 6-page public allow-list
- [ADR-0014](../../docs/architecture/ADR-0014-compulsory-go-and-open-source-source-code-documentation.md) — Compulsory Go & Open-Source documentation standards
- [ADR-0017](../../docs/architecture/ADR-0017-system-setup-and-bootstrap-process.md) — Idempotent setup & bootstrap
- [ADR-0024](../../docs/architecture/ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md) — Quantum-safe cryptography & AEAD column/field encryption
- [ADR-0025](../../docs/architecture/ADR-0025-eu-gdpr-compliance-and-user-data-subject-rights.md) — EU GDPR compliance & Data-Subject Rights
