# Changelog — PrincessPink Repository

All notable **repository-wide, architectural, CI/CD, local-stack, and Phase/Wave milestone changes** to **PrincessPink** are documented in this file.

> **Versioning & Maintenance Policy (`GOWORK=off` Multi-Module Monorepo — No Platform Version Before Phase 4+):**
> PrincessPink has **no monolithic platform version** until at least **Phase 4** in [`docs/ROADMAP.md`](docs/ROADMAP.md) is finished and signed off (see [`docs/Concept.md` §3.5](docs/Concept.md#35-independent-microservice-versioning)).
> Every shared library (`libs/*`), CLI tool (`tools/*`), and microservice (`services/*`) is built standalone (`GOWORK=off`) and maintains its own independent Semantic Version (`VERSION`), Git tag (`libs/<name>/vX.Y.Z`, `tools/<name>/vX.Y.Z`, `<service>/vX.Y.Z`), and detailed [`CHANGELOG.md`](#per-module--per-service-changelogs).
> Accordingly, entries below are grouped by **Roadmap Phases and Signed-Off Waves** rather than synthetic platform SemVer tags.
>
> **When to update this file:** Update `CHANGELOG.md` **only** on Phase/Wave sign-offs, newly accepted ADRs, cross-cutting root tooling/CI/Compose/refdata changes (`Makefile`, `.github/workflows/*`, `.golangci.yml`, `qodana.yaml`, `compose.yaml`, `deploy/local/`, `data/refdata/`), workspace Go toolchain baseline upgrades, or adding/removing entries in the [module index](#per-module--per-service-changelogs) (see [`CONTRIBUTING.md`](CONTRIBUTING.md)). Routine single-module feature/fix PRs, Dependabot updates, and `prepare-release.yml` cascades belong strictly in each module's own `CHANGELOG.md`.

The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/) milestones, with component-level [Semantic Versioning](https://semver.org/spec/v2.0.0.html) inspectable anytime via `make versions` or `make release-plan`.

## [Unreleased]

<!-- Record repository-wide root changes (accepted ADRs, Go toolchain jumps, CI/Makefile/Compose/refdata updates) here during the active Wave/Phase, then promote into a dated `## [Phase N — ...]` milestone heading upon Wave/Phase sign-off. Do NOT mirror single-module patch/minor bumps here. -->

### Added

- Accepted [`ADR-0026`](docs/architecture/ADR-0026-ingame-currency-love-pound-pricing-child-support-and-economy.md) (**In-Game Currency "Love Pound" & "Love pennies", Reproductive Pricing, Child Support & Role-Play Economy**): designed `1 Love Pound (L£ 1.00 / 1 LP) = 100 Love pennies (100 lp)` exact integer double-entry accounting owned by `services/economy-service` (`snet-character-sheet`, Eco Tier `2B`, isolated 9th encrypted PG 19+ schema `economy.*` with `ECONOMY_KEK_FILE` & `ECONOMY_EVENTS` stream) and `services/attr-wallet-balance` (Tier `2A`, added to Phase 2 Wave `2C` as `P2-72` with consumer-side `EconomyReader` graceful fallback), backed by `ML-DSA-65`-signed `economy_reference_curves.sqlite` unifying consistent pricing for contraceptives/drugs/diagnostics/clinical care, age-stepped 18-year child support, founder starting endowments, multi-channel earning, asynchronous P2P transfers/payment requests, and Group-isolated GM grants/stipends/reversals; phased across Phase 2 `attr-wallet-balance` (`P2-72`) & sheet/route integration (`P2-40`, `P2-63`, `P2-66`–`P2-68`, `P2-70`), Phase 3 core economy launch, Phase 4 live-birth child support/inheritance/bounties/handbooks, and Phases 4.5–5 cloud hardening across [`docs/Concept.md`](docs/Concept.md), [`docs/domain/data-models.md`](docs/domain/data-models.md), [`docs/ROADMAP.md`](docs/ROADMAP.md), C4/API/Setup/Developer/Scientist/Checklist guides, and root docs.
- Accepted [`ADR-0027`](docs/architecture/ADR-0027-fractioned-character-life-segments-and-standalone-timeline-semantics.md) (**Fractioned Character Life Segments, Fixed-`T_sim` Non-Aging Standalone Runs & Irreversible Post-Death Gap Decisions**): introduced disjoint PostgreSQL 19+ GiST simulated segments `character_registry.character_simulated_segments` (31st table in `character_registry.*`, 122 tables total), look-ahead `LIVE_PRIMARY` → `REPLAY_IMMUTABLE` clamping at next-segment boundary $G_{\text{end}}$, pure zero-write gap projection (`is_projected_unsimulated`), strictly fixed-`T_sim` non-aging `PLAYER_STANDALONE` execution with pregnancy-only overlays on conception, deferred owning-Player irreversible post-death gap choice (`post_death_gap_decision`: `PENDING` → `LOCK_LIFE_FINAL` | `ALLOW_GAP_SIMULATION`) guarded by an accessible pure-Go HTML/HTMX **Attention Confirmation Dialog** + DB `BEFORE UPDATE` immutability trigger, `REALISTIC_FOG` earlier-era death masking, non-chronological economy idempotency (`<= 216`-month child-support cap, once-per-character estate inheritance), and `stats.*` interval-censoring stratification (`timeline_completeness_status`); added **`P2-73`** (`libs/proto v0.2.8` & `services/character-registry v0.2.0`) and phased downstream Wave `2D`–`2E` (`P2-63`, `P2-66`–`P2-68`, `P2-71`) and Phase 3–4 deliverables across [`docs/Concept.md`](docs/Concept.md), [`docs/domain/data-models.md`](docs/domain/data-models.md), [`docs/ROADMAP.md`](docs/ROADMAP.md), [`ADR-0026`](docs/architecture/ADR-0026-ingame-currency-love-pound-pricing-child-support-and-economy.md), C4/API/Developer/Scientist/Checklist guides, and root docs.
- Ongoing **Phase 2 (`Character Sheet, Chat, Static Website & Frontend MVP`)** execution — entering Wave `2C` (`54` `attr-*` calculator microservices starting on `P2-10` [`#174`](https://github.com/ladrost/princesspink/issues/174), incl. `P2-72` `attr-wallet-balance`) followed by Waves `2D` (`P2-73`, `sheet-aggregator`, `portrait-renderer`) and `2E` (`frontend-*` & E2E verification).

### Changed

- Amended [`ADR-0024`](docs/architecture/ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md) and updated [`docs/PHASE5_AZURE_GITHUB_CHECKLIST.md`](docs/PHASE5_AZURE_GITHUB_CHECKLIST.md) alongside all architecture, setup, data-model, roadmap, and root documentation to standardize cloud hosting on **Sweden Central (`swedencentral`, EU/EEA; fallback `germanywestcentral`/`westeurope` if needed)**, adopt **Azure Key Vault Premium** (FIPS 140-3 Level 3 HSM-backed keys) over single-tenant Managed HSM for cost efficiency without sacrificing cryptographic safety, and add a quantitative **Azure Database for PostgreSQL 19+ Flexible Server sizing and benchmark guide** (`§6.3`, recommending `Standard_D4ds_v5` + Built-in PgBouncer + Premium SSD v2 + Zone-Redundant HA for production launch across all 9 schemas / 122 tables / 16 direct-DB microservices).

## [Phase 2 — Waves 2A & 2B] - 2026-12-22

Milestone sign-off completing `9 of 71` Phase 2 board tasks (`P2-01`–`P2-09`) across core contracts, local multi-schema Compose, signed biological reference datasets, and backend domain services.

### Added

- **Phase 2 Contracts & Reference Data (Wave `2A`):**
  - Promoted Phase 2 gRPC/Protobuf and NATS JetStream schemas (`website/v1`, `chat/v1`, `character/v1`, `attribute/v1`, `gamification/v1`, additive `useradmin/v1` stats-change actions) in [`libs/proto`](libs/proto/CHANGELOG.md).
  - Expanded [`compose.yaml`](compose.yaml) and [`deploy/local/`](deploy/local/README.md) to 4 isolated PostgreSQL 19+ schemas (`user_admin`, `website`, `chat`, `character_registry`), 10 least-privilege roles, and 6 encrypted NATS JetStream streams + `ECO_STATE` KV.
  - Added [`tools/refdata`](tools/refdata/CHANGELOG.md) and `ML-DSA-65` + `SHA-384`-signed read-only biological reference datasets (`desire_reference_curves.sqlite`, `mammary_reference_curves.sqlite`, `manifest.json`) in [`data/refdata/`](data/refdata/README.md) with `make refdata-verify`.
- **Core Phase 2 Backend Services (Wave `2B`):**
  - Implemented [`services/website-service`](services/website-service/CHANGELOG.md), [`services/chat-world-registry`](services/chat-world-registry/CHANGELOG.md), [`services/chat-service`](services/chat-service/CHANGELOG.md), and [`services/character-registry`](services/character-registry/CHANGELOG.md), and wired [`services/user-admin`](services/user-admin/CHANGELOG.md) to live Post-Quantum Hybrid mTLS upstreams.
- **Multi-Module Release & Static-Analysis Tooling:**
  - Added pure-Go [`tools/releaseprep`](tools/releaseprep/CHANGELOG.md), root `Makefile` targets (`release-plan`, `release-prep`, `release-verify`, `tag-missing`, `tag-push`), [`.github/workflows/prepare-release.yml`](.github/workflows/prepare-release.yml), and [`docs/RELEASE_AUTOMATION.md`](docs/RELEASE_AUTOMATION.md).
  - Added `goimports`/`goimports-check` and `gosec` gates to [`Makefile`](Makefile) and [`.github/workflows/ci.yml`](.github/workflows/ci.yml); added shared outbound gRPC TLS helpers (`GRPCClientTLSConfig` in [`libs/config`](libs/config/CHANGELOG.md) and `grpcutil.DialClient` in [`libs/proto`](libs/proto/CHANGELOG.md)); unified PR/`push` to `main` change-aware CI matrices; restricted Qodana `DuplicatedCode` to `SAME_FILE` via `.idea/inspectionProfiles/Project_Default.xml`.

### Changed

- Updated [`docs/BIOLOGY_SCIENTIST_GUIDE.md`](docs/BIOLOGY_SCIENTIST_GUIDE.md) and Phase 1–5 specs across [`docs/ROADMAP.md`](docs/ROADMAP.md) to incorporate Wave `2A`–`2B` deliverables and extraordinary Phase 4.5 / Phase 5 pre-flight planning ([`docs/PHASE5_AZURE_GITHUB_CHECKLIST.md`](docs/PHASE5_AZURE_GITHUB_CHECKLIST.md)).

## [Phase 1 — Platform Foundation] - 2026-12-13

Milestone sign-off completing all `26 of 26` Phase 1 board tasks (`P1-01`–`P1-25`, `P1-81`) and Exit Audit [`#133`](https://github.com/ladrost/princesspink/issues/133).

### Added

- **Shared Go Platform Libraries (`libs/`):** Implemented and independently SemVer-tagged all six standalone Go `1.27.5` modules (`uuid`, `config`, `crypto`, `logging`, `telemetry`, `proto`) with zero internal pseudo-versions (`P1-25` / `#148`), `doc.go` docs, and runnable `Example*` tests.
- **First Stateful Microservice (`services/user-admin`):** Delivered 23-table encrypted PostgreSQL 19+ schema, Argon2id+AEAD auth, `ML-DSA-65` JWT/JWKS, 4-role RBAC, Group lifecycle, per-user `user_erasure_keys` EU GDPR `GdprService` + `gdpr-sweep`, Testcontainers integration tests, and 0-CVE Linux `distroless/static` container.
- **Linux-Only Build, CI/CD & Quality Gates:** Implemented root [`Makefile`](Makefile) (`MODULE=`/`SERVICE=` scoping, `GOWORK=off`, `70.0%–90.0%` `services/*` statement coverage gate via `make test-cover`), [`.github/workflows/ci.yml`](.github/workflows/ci.yml) (with JetBrains Qodana [`qodana.yaml`](qodana.yaml)), [`.github/workflows/release-service.yml`](.github/workflows/release-service.yml), [`.github/workflows/security.yml`](.github/workflows/security.yml), [`.github/dependabot.yml`](.github/dependabot.yml), module templates under [`docs/templates/`](docs/templates/README.md), and [`docs/GO_UPGRADE_CHECKLIST.md`](docs/GO_UPGRADE_CHECKLIST.md).
- **Local Linux Stack & Bootstrap:** Delivered root [`compose.yaml`](compose.yaml), `postgres:19-alpine`, AES-256 disk-encrypted NATS JetStream, and idempotent `make setup-local` / `make setup-verify` / `make setup-reset-local` workflows.
- **Quantum-Safe & GDPR Architecture Records:** Accepted [`ADR-0024`](docs/architecture/ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md) and [`ADR-0025`](docs/architecture/ADR-0025-eu-gdpr-compliance-and-user-data-subject-rights.md) alongside PostgreSQL 19+ baseline upgrades.

### Security

- Established pure-Go Post-Quantum Hybrid TLS 1.3 / mTLS (`SecP384r1MLKEM1024` / `X25519MLKEM768`), FIPS 204 `ML-DSA-65`/`87` signing, `hpke.MLKEM1024P384()` DEK wrapping, `ppenc1` AEAD, `HMAC-SHA-384` blind indexes, and pure-Go `libs/crypto/sqlitevfs` (`ADR-0024`), plus full Regulation (EU) 2016/679 privacy-by-design (`ADR-0025`).

## [Phase 0 — Concept & Architecture] - 2026-12-02

Milestone sign-off completing all 6 Phase 0 exit gates and cross-cutting Exit Audit [`#54`](https://github.com/ladrost/princesspink/issues/54).

### Added

- Published [`docs/Concept.md`](docs/Concept.md), [`docs/domain/data-models.md`](docs/domain/data-models.md), [`docs/api/`](docs/api/README.md), [`docs/architecture/system-context.md`](docs/architecture/system-context.md), [`docs/architecture/c4-model.md`](docs/architecture/c4-model.md), [`docs/DEVELOPER_GUIDE.md`](docs/DEVELOPER_GUIDE.md), [`docs/SETUP.md`](docs/SETUP.md), [`docs/ROADMAP.md`](docs/ROADMAP.md), [`AGENTS.md`](AGENTS.md), and [`CONTRIBUTING.md`](CONTRIBUTING.md).
- Accepted foundational Architecture Decision Records [`ADR-0001`](docs/architecture/ADR-0001-minimum-postgresql-version.md) through [`ADR-0023`](docs/architecture/ADR-0023-linux-binaries-only-for-dev-test-and-prod.md) *(with [`ADR-0024`](docs/architecture/ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md) & [`ADR-0025`](docs/architecture/ADR-0025-eu-gdpr-compliance-and-user-data-subject-rights.md) accepted in early Phase 1)*.

---

## Per-Module & Per-Service Changelogs

For detailed component-level release histories, version pins, and container/module tags, consult each standalone module's `CHANGELOG.md` and `VERSION` (or run `make versions`):

- **Shared Libraries (`libs/`):**
  [`libs/config`](libs/config/CHANGELOG.md) · [`libs/crypto`](libs/crypto/CHANGELOG.md) · [`libs/logging`](libs/logging/CHANGELOG.md) · [`libs/proto`](libs/proto/CHANGELOG.md) · [`libs/telemetry`](libs/telemetry/CHANGELOG.md) · [`libs/uuid`](libs/uuid/CHANGELOG.md)
- **Tools (`tools/`):**
  [`tools/refdata`](tools/refdata/CHANGELOG.md) · [`tools/releaseprep`](tools/releaseprep/CHANGELOG.md)
- **Microservices (`services/`):**
  [`services/character-registry`](services/character-registry/CHANGELOG.md) · [`services/chat-service`](services/chat-service/CHANGELOG.md) · [`services/chat-world-registry`](services/chat-world-registry/CHANGELOG.md) · [`services/user-admin`](services/user-admin/CHANGELOG.md) · [`services/website-service`](services/website-service/CHANGELOG.md)
