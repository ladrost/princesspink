# Security Policy

Security and privacy are foundational to **PrincessPink**. Our architecture incorporates defense-in-depth controls across authentication, authorization, data storage, container hardening, and automated vulnerability scanning (see [`docs/Concept.md`](docs/Concept.md#42-user-administration--security-service) and [`ADR-0010`](docs/architecture/ADR-0010-user-admin-auth-rbac-and-group-management.md)).

If you discover a security vulnerability in PrincessPink, **please report it privately** so we can investigate, remediate, and coordinate disclosure responsibly.

---

## Reporting a Vulnerability (Private Disclosure Only)

> **Important:** **Do NOT open a public GitHub issue, pull request, or public discussion** for suspected security vulnerabilities, exploit Proof-of-Concepts (PoCs), or leaked credentials. Public disclosure puts users and operators at risk before a fix is available.

### Primary Reporting Channel: GitHub Private Vulnerability Reporting

Please submit vulnerability reports privately through **GitHub Security Advisories**:

1. Navigate to the repository's **Security** tab on GitHub:
   `https://github.com/ladrost/princesspink/security/advisories/new`
2. Click **"Report a vulnerability"** to open a private advisory form visible only to the project maintainers and you.
3. Provide the details listed in [What to Include in Your Report](#what-to-include-in-your-report).

Using GitHub Security Advisories allows maintainers to collaborate with you privately, test fixes in a private temporary fork, request a CVE identifier when appropriate, and publish a coordinated advisory once patched.

If GitHub Private Vulnerability Reporting is temporarily unavailable, please contact the repository maintainer (`@ladrost`) privately without posting technical vulnerability details in any public issue, comment, or commit.

---

## What to Include in Your Report

To help us triage and reproduce the issue quickly, please include as much of the following as possible:

- **Affected Component(s):** Specific microservice (`services/<service-name>`), shared library (`libs/<module>`), Protobuf/API contract, container definition, Kubernetes/Helm manifest, CI/CD workflow (`.github/workflows/`), or architectural specification.
- **Affected Version(s):** Service `VERSION` or scoped Git tag (`<service>/v<MAJOR.MINOR.PATCH>`), commit SHA, Go toolchain version (`go.work`), and runtime environment (OS/architecture, PostgreSQL version, Docker/Kubernetes setup).
- **Vulnerability Class & Summary:** A clear description of the issue (e.g., authentication or MFA bypass, RBAC/IDOR cross-group data exposure, SQL injection, SQLite artifact path traversal, JWT/refresh-token handling flaw, XSS/CSRF/WebSocket hijacking, resource exhaustion/DoS, PII/secret leakage, dependency CVE, or content-policy filter bypass).
- **Reproduction Steps / PoC:** Step-by-step instructions, a minimal request/payload sequence, or a failing Go test case using **synthetic, non-production data only**.
- **Impact Assessment:** What an attacker can achieve (confidentiality, integrity, availability) and what privileges or preconditions are required (unauthenticated, `PLAYER`, `GAME_MASTER`, `SYSTEM_ADMIN`, `SCIENTIST`, cluster-internal).
- **Suggested Remediation (Optional):** Any proposed fix, mitigation, or patch ideas you wish to share.

---

## Supported Versions

PrincessPink is currently in **Phase 0 (Architectural Foundation)**—no production microservice releases have been published yet. Security reports concerning architectural specifications, shared platform designs, build tooling, CI/CD workflows, and upcoming Phase 1+ libraries and services are welcome and actively reviewed.

Once microservices begin releasing under PrincessPink's **independent per-service Semantic Versioning** model (`services/<service-name>/VERSION` and scoped tags `<service-name>/v<MAJOR.MINOR.PATCH>`; see [`docs/Concept.md`](docs/Concept.md#35-independent-microservice-versioning) and [`ADR-0009`](docs/architecture/ADR-0009-github-actions-ci-cd.md)), security support follows this policy:

| Component / Branch | Support Status | Notes |
| :--- | :--- | :--- |
| **`main` branch** | Supported | Active development and security fixes. |
| **Latest release per microservice (`<service>/vX.Y.Z`)** | Supported | Security fixes are published as independent patch or minor releases for each affected service. |
| **Older microservice releases** | Not supported | Users and operators are expected to upgrade to the latest release of the affected service. |
| **Go Toolchain (`go.work`)** | **Go 1.27+** (`toolchain go1.27.4`) | Aligned with the upstream [Go Security Policy](https://go.dev/security/policy) (two most recent Go major releases). |
| **PostgreSQL Baseline ([ADR-0001](docs/architecture/ADR-0001-minimum-postgresql-version.md))** | **PostgreSQL 18+** | Supported through upstream PostgreSQL 18 security runway. |

---

## Response & Coordinated Vulnerability Disclosure (CVD) Process

We are committed to handling every report transparently, promptly, and respectfully:

1. **Acknowledgment:** We aim to acknowledge receipt of your report within **3 business days** via the private GitHub Security Advisory thread.
2. **Triage & Assessment:** Within **7 days**, maintainers will evaluate reproducibility, determine affected components, and assess severity (using CVSS alongside PrincessPink's domain threat model, such as cross-player or cross-group authorization boundaries).
3. **Ongoing Updates:** While investigating and developing a fix, we will share status updates at least every **14 days**.
4. **Remediation & Verification:** Fixes are developed and reviewed in a private advisory fork, accompanied by regression tests and full quality/security verification (`make check`, `govulncheck`, Trivy container scans, and `buf` checks as applicable).
5. **Release & Public Advisory:** Once patched and released (as updated independent service version(s) `<service>/v<VERSION>`), we will publish the GitHub Security Advisory, request a CVE when warranted, and—with your permission—credit you for the discovery.
6. **Disclosure Window:** We follow a standard **90-day coordinated disclosure window** from initial report receipt. If remediation requires additional time (for example, coordinated upgrades across upstream dependencies), we will discuss an adjusted timeline with you openly.

---

## Scope & Safe Harbor

### In Scope

Security reports covering any of the following areas in the PrincessPink repository are in scope:

- **Authentication, Sessions & MFA (`user-admin`, [ADR-0010](docs/architecture/ADR-0010-user-admin-auth-rbac-and-group-management.md)):** `Argon2id` password hashing weaknesses, timing/account-enumeration leaks (including email verification or banned-account probing), Ed25519 JWT validation or key-rotation flaws, refresh-token rotation or reuse-detection bypasses, failure of immediate `user.session.revoked` / `user.banned` / `user.gm_role.revoked` revocation across `frontend-gateway` and `wss://` WebSockets, TOTP/WebAuthn MFA bypasses, and session fixation/hijacking.
- **Authorization & RBAC Boundaries:** Privilege escalation between `PLAYER`, `GAME_MASTER`, `SYSTEM_ADMIN`, and `SCIENTIST` roles (including `SYSTEM_ADMIN` MFA bypasses, **self-registration privilege escalation attempting to sign up as `GAME_MASTER` or `SYSTEM_ADMIN` instead of strictly `PLAYER` | `SCIENTIST`**, **re-invocation or bypass of the one-time sealed `BootstrapSystemAdmin` setup lock (`user_admin.system_state`)**, **any violation of `SYSTEM_ADMIN` hard single-role exclusivity** [holding `PLAYER`/`GAME_MASTER`/`SCIENTIST` roles, owning characters, joining/managing Groups, or accessing `/science/*`], **peer `GM_PROMOTION_REQUEST` self-promotion, `SCIENTIST` promotion, or bypassing the `active_gm_count == 0` gate on `NominateInitialGameMaster`**, **unauthorized GM-role revocation or user banning / self-banning / banning the last `SYSTEM_ADMIN`**, unauthorized access to `/admin/website/*`, `/admin/users/*`, and `website-service`, **any `SCIENTIST` bypass into role-play, Groups, character sheets/portraits, Chat, or simulation starts [`GROUP` or `PLAYER_STANDALONE`], or non-`SCIENTIST` access to `/science/*` and `stats-*`**), **bypasses of the strict 6-page public webpage allow-list / default-deny login wall** (any unauthenticated access to microservice webpages outside Landing Page `/`, Imprint `/imprint`, Privacy Policy `/privacy`, Sign In `/auth/sign-in`, SignUp `/auth/sign-up`, and Password Reset `/auth/password-reset`, or unauthorized role access to authenticated `/pages/:slug`, `/portal/*`, `/science/*`, `/portraits/*`, `/sheets/*`, `/sheets/lineage*`, `/sheets/transfers*`, `/account/gm-promotion`, `/gm/*`, `/admin/*`, or `/chat/*`), **statistical disclosure control / k-anonymity (`k >= 10`) suppression bypasses, individual re-identification, or PII/microdata leakage through `stats-*` or `/science/exports/*` ([ADR-0015](docs/architecture/ADR-0015-scientific-access-role-and-biology-statistics-microservices.md))**, unauthorized access to internal `SYSTEM_SEED` bootstrap endpoints, cross-group data leaks, unauthorized access to another Player's characters or private Direct Messages, **cross-owner lineage / family-tree redaction bypasses (`docs/Concept.md` §2.12: exposing any field beyond `(uuid, name, date_of_birth)` on non-owned characters across `LineageService`, `attr-lineage-depth`, `gamification-service`, or HTML/SVG DOM, portrait or sheet IDOR probing on non-owned lineage UUIDs, lateral expansion of non-owned co-parents, cross-viewer cache leakage or stale owned-node access after a character transfer, `REALISTIC_FOG` unborn spoilers, or unauthenticated access to `/sheets/lineage*`)**, unauthorized GM activation of Player-owned characters as NPCs, **unauthorized simulation starts (including any Player, `SCIENTIST`, or `SYSTEM_ADMIN` attempt to start a simulation inside a Group, bypasses of `PLAYER_STANDALONE` mutual-ownership / off-group / outside-all-Group-membership-timelines isolation or concurrent Group-join locking, bypasses of simultaneous alive-and-fertile preconditions, or bypasses of the strict 2-character `1 MALE + 1 FEMALE` cardinality limit)**, bypasses of `REPLAY_IMMUTABLE` attribute-history immutability locks (including unauthorized Player/GM manual mutations, male/non-pregnancy attribute writes, or writes outside the scoped `[started_at_sim, recovery_end_sim]` allow-list and owning `PREGNANCY.group_id` / `SIMULATION_RUN` boundary during reappearance pregnancies), race conditions or unauthorized hijacking in `NPC_OWNERSHIP_CLAIM` (e.g., claiming a character with a `PENDING` parental agreement or while already owning an era-alive PC), **bypasses in asynchronous Player-to-Player `CHARACTER_TRANSFER` workflows (including missing dual acceptance, accepting or prolonging expired offers past 7 days / exceeding 3 initiator-only prolongations, counterparty/GM prolongation, private-character enumeration or block-list bypass in `REQUEST` offers, unauthenticated magic-link acceptance bypassing the login wall on `/sheets/transfers*`, unauthorized/non-managing-GM or Player/Admin reversal, reverting an `IN_GROUP` transfer after the Group is `ARCHIVED`, or reverting an immediately non-reversible `OUTSIDE_GROUP` transfer)**, bypasses of single-character-per-group, point-in-time era-liveness, character-generation quota, or child `origin_group_id` constraints, and tampering with immutable audit logs, `website.page_revisions`, `stats.export_audits`, `user_admin.user_bans`, `CHARACTER_TRANSFER` immutability triggers, or `CHARACTER_ATTRIBUTE_HISTORY`.
- **Frontend Edge, Static Website & Real-Time Chat (`frontend-*`, `website-service`, `chat-*`, [ADR-0002](docs/architecture/ADR-0002-world-chat-microservices-and-server-selection.md), [ADR-0013](docs/architecture/ADR-0013-static-website-service-and-public-results-presentation.md)):** Cross-Site Scripting (XSS) or HTML sanitization bypasses in Markdown-authored static pages (Landing Page, Imprint, Privacy Policy, authenticated custom static pages), CSP bypasses, deletion/unpublishing of protected system legal slugs, bypasses of the PostgreSQL `PUBLIC`-scope lock (`landing`/`imprint`/`privacy` only) or microservice widget injection onto public pages, CDN/proxy caching of `/auth/*` or authenticated HTML responses (missing `Cache-Control: private, no-store`), open redirects on login `next` parameters, leakage of private/opt-out Group or Player PII through authenticated portal service results (`community_visibility`), Cross-Site Request Forgery (CSRF), insecure cookie attributes, WebSocket (`wss://`) authentication or channel-isolation flaws, rate-limit/anti-hopping bypasses, and bypasses of the zero-violence/zero-nudity content-policy filter.
- **Database, SQLite & Identifier Security ([ADR-0001](docs/architecture/ADR-0001-minimum-postgresql-version.md), [ADR-0007](docs/architecture/ADR-0007-shared-uuid-utilities.md)):** SQL injection (`pgx/v5` or SQLite), path traversal or file injection in per-female Egg-Reserve (`egg_reserve_<uuid>.sqlite`) or per-ejaculation (`ejaculation_<uuid>.sqlite`) artifact handling, nil/malformed UUID acceptance, or misuse of UUIDv7 as a cryptographic secret/token.
- **Privacy, Secrets & Observability ([ADR-0003](docs/architecture/ADR-0003-shared-logging-library.md), [ADR-0004](docs/architecture/ADR-0004-shared-opentelemetry-observability.md), [ADR-0006](docs/architecture/ADR-0006-shared-configuration-library.md)):** Leakage of PII (emails, chat bodies), credentials, DSNs, JWTs, or MFA secrets via `libs/logging`, `libs/config`, error responses, OpenTelemetry spans, or unintended public exposure of internal `/metrics` endpoints.
- **Resource Exhaustion / Denial of Service:** Unbounded concurrency or memory amplification in `Argon2id` verification, `sheet-aggregator` fan-out, recursive family-tree traversal on pedigree-collapsed bloodlines (`LineageService` `max_depth` / `max_nodes` bounds), WebSocket handling, batch parentless character generation, or SQLite gamete cohort generation.
- **Cloud Networking, Subnet Isolation & Transport Encryption ([ADR-0012](docs/architecture/ADR-0012-private-subnet-isolation-and-encrypted-cloud-communication.md)):** Accidental public IP / public subnet exposure of any backend service or PostgreSQL database, cross-namespace subnet sharing or pod-placement bypasses violating 1:1 namespace-to-subnet isolation, NSG or `NetworkPolicy` bypasses, plaintext cloud-internal communication (ingress-to-frontend HTTP, `insecure.NewCredentials()` gRPC, plaintext NATS, non-`verify-full` PostgreSQL, `WithInsecure()` OTLP, or plaintext `/metrics`), or missing mTLS certificate validation.
- **System Setup & First-Run Bootstrap ([ADR-0017](docs/architecture/ADR-0017-system-setup-and-bootstrap-process.md), [`docs/SETUP.md`](docs/SETUP.md)):** Any exposed unauthenticated setup endpoint (`/setup`, `/install`, `/bootstrap`) violating the 6-page public allow-list, bypasses of the irreversible `user_admin.system_state` seal or `BOOTSTRAP_ONBOARDING_ONLY` mandatory first-login password rotation & MFA gate, lingering ephemeral `BOOTSTRAP_ADMIN_PASSWORD` secrets mounted on runtime pods or retained in Key Vault after onboarding, cross-subnet over-privileged setup Jobs violating `<schema>_migrator` vs. `<schema>_app` least privilege, or unverified/tampered scientific reference SQLite artifacts.
- **Eco Modus On-Demand Scaling & Anti-Denial-of-Wallet ([ADR-0018](docs/architecture/ADR-0018-eco-modus-on-demand-microservice-activation.md)):** Any unauthenticated or wrong-role request capable of triggering tier wake-ups or node-pool scale-outs (Cloud Denial-of-Wallet), bypasses of MFA-verified `SYSTEM_ADMIN` gating on `EcoPolicyService`, over-privileged Kubernetes RBAC or PostgreSQL access granted to `eco-orchestrator`, leakage of internal pod/node metadata or PII in `/eco/status` readiness views or Prometheus presence metrics, or insecure/plaintext KEDA `ExternalPushScaler` / NATS scaler connections.
- **Private Technical System Administration & Dedicated Azure Credentials ([ADR-0016](docs/architecture/ADR-0016-technical-system-administration.md)):** Any public internet exposure of `/admin/system/*` on Azure Front Door / `frontend-gateway` (must return `404`), bypasses of private `snet-sysadmin` network isolation, authentication/RBAC/MFA/fresh-step-up bypasses on `frontend-sysadmin` or `sysadmin-service`, argument/flag/shell injection in ephemeral `sysadmin-azcli-runner` Jobs, over-privileged Azure RBAC (`id-princesspink-sysadmin-<env>`) or Kubernetes RBAC (`pods/exec`, `secrets` read) violating RG-scoped least privilege, leakage of Key Vault secret values or Egg-Reserve Blob data, or tampering with `sysadmin.action_executions` / `sysadmin.action_locks`.
- **Player Experience & AD&D Class Level Progression (`gamification-service`, [ADR-0019](docs/architecture/ADR-0019-player-experience-and-add-class-level-system.md)):** Unauthenticated access to `/sheets/progression*` or `/gm/progression`, RBAC bypasses letting `SCIENTIST`, `SYSTEM_ADMIN`, or non-GM `PLAYER` accounts access progression or `CAMPAIGN_ARCHITECT` presets, XP double-awarding or `xp_daily_caps` / zero-XP firewall bypasses, `REALISTIC_FOG` or `GM_SECRET` spoiler leakage through XP awards/notifications, cross-owner leakage in `GetCharacterXpContribution` or Punnett/comparison utilities, equipping locked cosmetics or bypassing hard platform capacity ceilings, or content-policy filter bypasses on Name Level Dynasty House Mottos.
- **Supply Chain, Containers & CI/CD ([ADR-0009](docs/architecture/ADR-0009-github-actions-ci-cd.md)):** Reachable vulnerabilities in Go dependencies (`govulncheck`), container privilege escalation or image hardening regressions (`distroless/static`), and GitHub Actions workflow permission or OIDC misconfigurations.

### Out of Scope

- Non-security bugs, biological simulation inaccuracies, or RPG balance issues (please open a regular public [GitHub Issue](https://github.com/ladrost/princesspink/issues)).
- Automated vulnerability scanner reports without demonstrated reachability or exploitability in PrincessPink (for example, unreachable transitive Go symbols excluded by `govulncheck`).
- Theoretical vulnerabilities in upstream third-party projects (Go stdlib, PostgreSQL, NATS, Kubernetes) that do not affect PrincessPink directly—please report upstream bugs to their respective maintainers (while still alerting us privately if a reachable CVE impacts our `go.mod` or container images).
- Any testing against third-party or community-hosted deployments without explicit owner authorization, as well as social engineering, phishing, or physical attacks against maintainers or contributors.

### Safe Harbor

We support good-faith security research. If you make a genuine effort to follow this policy—testing only on your own local environment or fork, avoiding privacy violations, data destruction, or service disruption, and reporting findings privately—the PrincessPink maintainers will work with you collaboratively and will not pursue legal action for your good-faith research.

---

## Security Architecture & Automated Controls

PrincessPink's security posture is documented in [`docs/Concept.md`](docs/Concept.md) and our Architecture Decision Records:

- **Go Single-Language & Pure-Go Static Hardening ([ADR-0011](docs/architecture/ADR-0011-go-as-sole-programming-language.md), [ADR-0008](docs/architecture/ADR-0008-multi-module-makefile-build-automation.md)):** All libraries and microservices are written in Go 1.27+ and built as `CGO_ENABLED=0`, `-trimpath` static binaries running in minimal, non-root `distroless/static` containers with read-only root filesystems and dropped Linux capabilities.
- **Authentication, Cryptography, 6-Page Public Surface, Sign-Up Governance, Static Website, Scientific Access & RBAC ([ADR-0010](docs/architecture/ADR-0010-user-admin-auth-rbac-and-group-management.md), [ADR-0013](docs/architecture/ADR-0013-static-website-service-and-public-results-presentation.md), [ADR-0015](docs/architecture/ADR-0015-scientific-access-role-and-biology-statistics-microservices.md)):** Strict **6-page public webpage allow-list** (Landing Page `/`, Imprint `/imprint`, Privacy Policy `/privacy`, Sign In `/auth/sign-in`, SignUp `/auth/sign-up` accepting strictly **`PLAYER` or `SCIENTIST`**—never `GAME_MASTER` or `SYSTEM_ADMIN`, Password Reset `/auth/password-reset`) with a default-deny login wall and explicit RBAC role permissions on every other microservice webpage (including the `SCIENTIST`-only Research Observatory at `/science/*` and `SYSTEM_ADMIN`-only `/admin/website/*` & `/admin/users/*`), `Argon2id` password hashing (`golang.org/x/crypto/argon2` with constant-time verification, dummy hashing on unknown accounts, and concurrency semaphores), short-lived PII-free Ed25519 (`EdDSA`) JWTs, `crypto/rand` (≥ 256-bit) rotating refresh tokens in `HttpOnly`, `Secure`, `SameSite=Strict` cookies with family revocation on reuse, real-time `user.session.revoked` / `user.banned` / `user.gm_role.revoked` revocation across `frontend-gateway` and `wss://`, TOTP/WebAuthn MFA (mandatory in all cloud environments for setup-only `SYSTEM_ADMIN`, configurable for `GAME_MASTER` & `SCIENTIST`), defense-in-depth 4-role RBAC (`PLAYER` / `GAME_MASTER` / `SYSTEM_ADMIN` / `SCIENTIST` with peer GM promotion, `active_gm_count == 0` initial-GM nomination, GM-role revocation, user banning, **hard single-role exclusivity barring `SYSTEM_ADMIN` from any other role**, and read-only non-gameplay confinement + k-anonymity `k >= 10` disclosure control for `SCIENTIST`), allow-list HTML sanitization + CSP + `Cache-Control: private, no-store` on auth/authenticated routes without third-party CMS stacks, and immutable PostgreSQL 18 `RETURNING OLD, NEW` audit trails.
- **Private Subnet Isolation, Encrypted Cloud Transport, Secrets & Database Isolation ([ADR-0001](docs/architecture/ADR-0001-minimum-postgresql-version.md), [ADR-0006](docs/architecture/ADR-0006-shared-configuration-library.md), [ADR-0012](docs/architecture/ADR-0012-private-subnet-isolation-and-encrypted-cloud-communication.md)):** All PrincessPink backend services (and PostgreSQL 18+, as well as `frontend` pods behind edge ingress) run exclusively in **private / non-public Azure VNet subnets** isolated **1:1 per Kubernetes namespace** (same namespace = same subnet; different namespaces = different subnets) with per-subnet Azure NSGs, pod-placement enforcement, and default-deny Kubernetes `NetworkPolicy`. **All communication—external and within the cloud—is encrypted** (TLS 1.3 externally, TLS 1.3 / mTLS ingress-to-frontend, mandatory mTLS gRPC, TLS 1.3 / mTLS NATS JetStream, TLS 1.3 `sslmode=verify-full` PostgreSQL 18+ with `SCRAM-SHA-256`/Microsoft Entra ID, TLS 1.3 / mTLS OTLP & `/metrics`, and HTTPS TLS 1.3 Azure Private Endpoints for Key Vault, ACR, Blob Storage, and Azure Monitor), backed by Azure Key Vault + Secrets Store CSI Driver with `*_FILE` indirection, `config.Secret` redaction, fail-fast startup TLS checks, per-service schemas, and strictly parameterized `pgx/v5` queries.
- **Hardened First-Run Setup & Bootstrap ([ADR-0017](docs/architecture/ADR-0017-system-setup-and-bootstrap-process.md), [`docs/SETUP.md`](docs/SETUP.md)):** Zero unauthenticated web setup wizards; namespace-scoped pure-Go `migrate`/`bootstrap` Jobs using separate `<schema>_migrator` vs. `<schema>_app` PostgreSQL 18+ roles; irreversible singleton `user_admin.system_state` seal (`REVOKE DELETE` + immutability trigger); restricted `BOOTSTRAP_ONBOARDING_ONLY` first-login password rotation & mandatory cloud MFA enrollment with ephemeral Key Vault secret purge; two-person audited break-glass `user-admin admin-recover-mfa` recovery inside `snet-user-admin`; and automated Stage 8 `setup-verify` enforcement prior to public edge cutover.
- **Private Technical System Administration ([ADR-0016](docs/architecture/ADR-0016-technical-system-administration.md)):** Strictly isolated inside private subnet `snet-sysadmin` reachable exclusively via Private Internal Load Balancer over VPN/ExpressRoute/Bastion (public Azure Front Door & `frontend-gateway` return `404` on `/admin/system/*`); enforces post-login `SYSTEM_ADMIN` + mandatory cloud MFA + fresh `<= 5 min` MFA step-up & typed target confirmation for `HIGH_IMPACT_PROTECTED` actions; restricts operations strictly to a closed compile-time `ActionRegistry` (zero arbitrary shell/`kubectl exec`/raw SQL; pure-Go Azure SDK first + zero-shell ephemeral `sysadmin-azcli-runner` Jobs invoking `/usr/bin/az` via `exec.CommandContext` with fixed `[]string` arg vectors); uses dedicated RG-scoped Azure credentials (`id-princesspink-sysadmin-<env>`) explicitly denying IAM writes, Key Vault secret-value reads, Egg-Reserve Blob data reads, and VNet/NSG edits; and seals correlated immutable trails in `sysadmin.action_executions` + `user_admin.audit_logs` + Azure Activity Logs (`x-ms-client-request-id`).
- **Zero-Trust Eco Modus Activation ([ADR-0018](docs/architecture/ADR-0018-eco-modus-on-demand-microservice-activation.md)):** Strict login-wall and RBAC enforcement at `frontend-gateway` prior to any tier wake-up (blocking unauthenticated Denial-of-Wallet attacks), `Cache-Control: private, no-store` + strict CSP on `/eco/status`, pure-Go `eco-orchestrator` (`snet-observability`) with read-only Kubernetes RBAC and zero PostgreSQL credentials communicating with AKS-managed KEDA (`snet-aks-system`) over mandatory mTLS (TLS 1.3), bounded KEDA `maxReplicaCount`, and MFA-verified `SYSTEM_ADMIN` audit trails (`user_admin.audit_logs`) on all Eco Modus policy changes.
- **Identifier & Logging Hygiene ([ADR-0003](docs/architecture/ADR-0003-shared-logging-library.md), [ADR-0007](docs/architecture/ADR-0007-shared-uuid-utilities.md)):** Strict RFC 9562 UUIDv7 validation for entity IDs and canonical SQLite artifact filenames (preventing path traversal), mandatory `libs/logging` `ReplaceAttr` redaction, and non-PII `user_uuid` logging.
- **Automated Security Scanning ([ADR-0009](docs/architecture/ADR-0009-github-actions-ci-cd.md)):**
  - `govulncheck` reachability analysis against the Go Vulnerability Database (`make vuln` and scheduled weekly CI scans).
  - `golangci-lint` v2 (`make lint`), JetBrains Qodana Go static analysis (`make qodana`), Go race detector (`make test-race`), and GitHub CodeQL for Go.
  - Trivy container image vulnerability scanning failing on `HIGH` and `CRITICAL` CVEs (`make docker-scan` and release pipelines).
  - Least-privilege GitHub Actions workflows, SHA-pinned third-party Actions, and keyless Azure OIDC Workload Identity Federation.

### Running Security Checks Locally

Contributors and operators can run our local Go and container vulnerability checks anytime using the root [`Makefile`](Makefile):

```bash
# Install Go security and lint tools (govulncheck, golangci-lint, buf)
make tools

# Scan Go modules for reachable known vulnerabilities (Go Vulnerability Database)
make vuln

# Run the full quality & security gate (fmt-check, vet, lint, test-race, vuln)
make check

# Run JetBrains Qodana static analysis (requires Qodana CLI)
make qodana

# Scan built container images with Trivy (HIGH and CRITICAL)
make docker-scan
```
