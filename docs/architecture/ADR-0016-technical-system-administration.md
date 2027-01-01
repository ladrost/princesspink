# ADR-0016: Private Technical System Administration (`frontend-sysadmin` & `sysadmin-service`) — Predefined Operations, Dedicated Azure Credentials, Sandboxed Azure CLI & Operations UI/UX

- **Status:** Accepted
- **Date:** 2026-12-01
- **Deciders:** PrincessPink Architecture
- **Related Documents:** [`docs/Concept.md`](../Concept.md), [`docs/ROADMAP.md`](../ROADMAP.md), [`docs/SETUP.md`](../SETUP.md), [`README.md`](../../README.md), [`AGENTS.md`](../../AGENTS.md), [`SECURITY.md`](../../SECURITY.md), [`CONTRIBUTING.md`](../../CONTRIBUTING.md), [`ADR-0001`](ADR-0001-minimum-postgresql-version.md), [`ADR-0002`](ADR-0002-world-chat-microservices-and-server-selection.md), [`ADR-0003`](ADR-0003-shared-logging-library.md), [`ADR-0004`](ADR-0004-shared-opentelemetry-observability.md), [`ADR-0005`](ADR-0005-shared-grpc-protobuf-contracts.md), [`ADR-0006`](ADR-0006-shared-configuration-library.md), [`ADR-0007`](ADR-0007-shared-uuid-utilities.md), [`ADR-0008`](ADR-0008-multi-module-makefile-build-automation.md), [`ADR-0009`](ADR-0009-github-actions-ci-cd.md), [`ADR-0010`](ADR-0010-user-admin-auth-rbac-and-group-management.md), [`ADR-0011`](ADR-0011-go-as-sole-programming-language.md), [`ADR-0012`](ADR-0012-private-subnet-isolation-and-encrypted-cloud-communication.md), [`ADR-0013`](ADR-0013-static-website-service-and-public-results-presentation.md), [`ADR-0014`](ADR-0014-compulsory-go-and-open-source-source-code-documentation.md), [`ADR-0015`](ADR-0015-scientific-access-role-and-biology-statistics-microservices.md), [`ADR-0017`](ADR-0017-system-setup-and-bootstrap-process.md), [`ADR-0018`](ADR-0018-eco-modus-on-demand-microservice-activation.md), [`ADR-0022`](ADR-0022-websocket-website-ui-counterparts-and-internal-data-transfer.md)

---

## Context

PrincessPink runs 35+ independently versioned Go microservices across isolated private subnets on **Microsoft Azure Kubernetes Service (AKS)** alongside **Azure Database for PostgreSQL Flexible Server (19+)**, **NATS JetStream**, **Azure Key Vault Premium** (FIPS 140-3 Level 3 HSM-backed keys), **Azure Container Registry (ACR)**, **Azure Blob Storage** (encrypted Egg-Reserve and Ejaculation SQLite artifacts), **Azure Front Door**, **OpenTelemetry / Prometheus / Azure Monitor**, and **Eco Modus** scale-to-zero orchestration ([ADR-0018](ADR-0018-eco-modus-on-demand-microservice-activation.md), [ADR-0024](ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md)).

Previously accepted ADRs grant the exclusive **`SYSTEM_ADMIN`** role authority over Static Website editorial publishing (`/admin/website/*`, [ADR-0013](ADR-0013-static-website-service-and-public-results-presentation.md)), User & Role Governance (`/admin/users/*`, [ADR-0010](ADR-0010-user-admin-auth-rbac-and-group-management.md)), and Eco Modus policies ([ADR-0018](ADR-0018-eco-modus-on-demand-microservice-activation.md)), yet day-to-day **technical administration of the game platform and its Azure/AKS infrastructure**—such as rolling restarts, deployment rollbacks, sanitized log diagnostics, Eco Modus tier overrides, PostgreSQL backup verification and non-destructive PITR preparation, NATS JetStream lag inspection, World Chat Server draining, TLS/JWT signing-key rotation, maintenance-mode toggling, and Stage 8 `setup-verify` checks—would otherwise force the System Administrator to log in directly to the **Microsoft Azure Portal (`portal.azure.com`)** or run ad-hoc local shell scripts.

Relying on the raw Azure Portal for routine game administration carries significant operational and security drawbacks:
1. **Excessive Blast Radius & Human Error:** Logging into the Azure Portal with broad subscription privileges exposes unrelated cloud resources and invites ad-hoc manual clicks that drift from Infrastructure-as-Code, bypass application-level safeguards (such as active-campaign checks or non-destructive backup workflows), and lack unified game-platform audit correlation.
2. **Operational Friction for Frequent Tasks:** Routine technical checks span Kubernetes workloads, internal PrincessPink microservices (`user-admin`, `eco-orchestrator`, `website-service`, `chat-world-registry`, `sim-clock`, `stats-aggregator`), NATS JetStream, PostgreSQL 19+, **Azure Key Vault Premium** metadata, and Azure Blob Storage—forcing operators to jump across multiple Azure blades and CLI terminals.
3. **Hard Architectural & Security Constraints (`ADR-0010`–`ADR-0018`):** Any built-in Technical System Administration subsystem must simultaneously satisfy six strict requirements:
   - **No Azure Portal Required for Day-to-Day Technical Administration:** Cover frequent technical, AKS, Azure PaaS, and platform-maintenance actions cleanly inside PrincessPink.
   - **Predefined-Only Action Model:** Every operational action must be as predefined, parameterized, and guardrailed as possible—zero arbitrary shell, zero raw `kubectl exec`, zero unconstrained `az` CLI input boxes, and zero raw gameplay SQL access.
   - **Dedicated Azure Credentials & Controlled Azure CLI Usage:** System Administration must authenticate to Azure using **its own dedicated, least-privilege Azure credentials** (never sharing game-workload identities or personal Subscription-Owner credentials) and may **in part use the Microsoft Azure CLI (`az`)** where beneficial—while upholding Go 1.27+ as the sole programming language for all PrincessPink application code ([ADR-0011](ADR-0011-go-as-sole-programming-language.md)).
   - **Private-Only & Strictly `SYSTEM_ADMIN`-Authenticated After Login:** Must never be exposed on the public internet edge, must preserve the strict **6-page public webpage allow-list** ([ADR-0013](ADR-0013-static-website-service-and-public-results-presentation.md)), must enforce mandatory MFA and **hard single-role exclusivity** ([ADR-0010](ADR-0010-user-admin-auth-rbac-and-group-management.md)), and must isolate itself in a dedicated private Azure VNet subnet ([ADR-0012](ADR-0012-private-subnet-isolation-and-encrypted-cloud-communication.md)).
   - **Dedicated Frontend UI/UX Look & Design:** Deliver an intuitive, high-contrast operational command-center UI/UX built natively in pure Go + Gin + HTMX + inline SVG—unifying technical operations with `/admin/website/*` and `/admin/users/*` under one coherent `SYSTEM_ADMIN` experience.
   - **Zero Gameplay / Zero PII Intrusion & Full Auditability:** Even a Technical System Administrator must remain structurally barred from playing the RPG, reading private Group Chats or Direct Messages, inspecting character sheets/genomes, or tampering with immutable audit trails.

We therefore establish **ADR-0016: Private Technical System Administration (`frontend-sysadmin` & `sysadmin-service`)**.

---

## Decision

PrincessPink implements a dedicated, **private-only Technical System Administration subsystem** deployed in its own isolated Kubernetes namespace and private Azure VNet subnet (**`sysadmin` → `snet-sysadmin`**)—composed of **`frontend-sysadmin`** (pure-Go + Gin Operations Console UI/UX), **`sysadmin-service`** (pure-Go control-plane backend owning column-encrypted **`sysadmin.*`** in PostgreSQL 19+ per [ADR-0024](ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md)), and an **ephemeral, strictly sandboxed `sysadmin-azcli-runner` Kubernetes `Job`** for the narrow set of predefined Azure CLI actions—operating exclusively with **its own dedicated, least-privilege Azure credentials (`id-princesspink-sysadmin-<env>`)**, a **closed catalog of predefined, risk-tiered actions**, mandatory **`SYSTEM_ADMIN` login + cloud MFA + fresh MFA step-up**, and **zero public internet exposure**.

### 1. Core Architectural Principles

1. **Zero Azure Portal Needed for Frequent Operations:** All frequent technical administration workflows—workload health/restarts/rollbacks, sanitized log diagnostics, Eco Modus profile & tier wake-pin management, PostgreSQL 19+ backup, `REPACK (CONCURRENTLY)` & non-destructive PITR clone preparation, SQLite/Blob health checks, NATS JetStream consumer inspection, PQ TLS/`ML-DSA-65` JWT & KEK/DEK key expiry & rotation, World Chat realm draining, planned-maintenance `sim-clock` freeze, Stage 8 `setup-verify`, and maintenance-mode toggling—are executed directly through `frontend-sysadmin`.
2. **Closed Predefined Action Catalog (Zero Arbitrary Commands):** Operators select exclusively from compile-time registered, strongly typed predefined actions (`ActionRegistry`) with enum/UUID/allow-list parameter validation, explicit risk tiers (`READ_ONLY`, `OPERATIONAL_MUTATION`, `HIGH_IMPACT_PROTECTED`), concurrency locking, and mandatory rationales. Arbitrary shell, `kubectl exec`, ad-hoc `az` strings, and raw SQL editors are **structurally forbidden**.
3. **Private Network Boundary + Strict Post-Login `SYSTEM_ADMIN` Only:** Technical System Administration is **never routed through public Azure Front Door / `snet-ingress`**. It is reachable exclusively over private operator connectivity (Azure VPN / ExpressRoute / Azure Bastion → Private Internal Load Balancer into `snet-sysadmin`), and still enforces a strict **default-deny login wall**, `role == SYSTEM_ADMIN`, mandatory cloud MFA (`REQUIRE_ADMIN_MFA=true`), and fresh MFA step-up for high-impact actions.
4. **Own Dedicated Least-Privilege Azure Credentials:** System Administration uses its own dedicated Azure identity (`id-princesspink-sysadmin-<env>`) scoped strictly to `rg-princesspink-<env>` with a custom least-privilege Azure RBAC role—never reusing game microservice Managed Identities, CI/CD OIDC deployment identities, or personal Subscription-Owner accounts.
5. **Pure-Go Azure SDK First + Sandboxed Ephemeral Azure CLI (`az`) Where Needed (`ADR-0011`):** `sysadmin-service` executes ~90% of actions directly in pure Go via **`azure-sdk-for-go`**, Kubernetes **`client-go`**, and internal **mTLS gRPC** (`CGO_ENABLED=0`, `distroless/static`, zero shell). Where a specific predefined Azure operational task genuinely benefits from the upstream Microsoft **Azure CLI (`az`)**, `sysadmin-service` dispatches an ephemeral, non-root `sysadmin-azcli-runner` Kubernetes `Job` whose compiled Go wrapper invokes `/usr/bin/az` via `exec.CommandContext` with an immutable argument slice (`[]string`, zero `/bin/sh`).
6. **Hard Separation of Duties & Zero Gameplay/PII Intrusion:** Technical administration preserves `SYSTEM_ADMIN`'s single-role exclusivity ([ADR-0010](ADR-0010-user-admin-auth-rbac-and-group-management.md))—zero access to private chat bodies, individual Player character sheets, genomes, Egg-Reserve gamete contents, or simulation-start actions.

---

### 2. Service Decomposition, Private-Only Network Boundary & 1:1 Subnet Isolation (`ADR-0012`)

To guarantee that even a complete compromise of public edge `snet-ingress` or `snet-frontend` cannot reach Technical System Administration—and to strictly uphold [ADR-0012](ADR-0012-private-subnet-isolation-and-encrypted-cloud-communication.md)'s 1:1 namespace-to-private-subnet isolation—Technical System Administration runs in its own **14th isolated subnet (`snet-sysadmin`, namespace `sysadmin`)**:

| Component | AKS Namespace (Private Subnet) | Network Exposure | Responsibilities |
| :--- | :--- | :--- | :--- |
| **`frontend-sysadmin`** (`services/frontend-sysadmin/`) | `sysadmin` (`snet-sysadmin`) | **Strictly Private** *(Private Internal Load Balancer / Private DNS `admin.internal.princesspink.<env>` via Azure VPN, ExpressRoute, or Azure Bastion; zero public IP; local loopback `127.0.0.1` in `ENVIRONMENT=local`)* | Pure-Go + **Gin** private Operations Console UI/UX serving `/admin/system/*` (and private `/auth/sign-in` / `/auth/mfa` / `/auth/logout` session gateway via `user-admin` over PQ mTLS, plus unified navigation links to `/admin/website/*` and `/admin/users/*`). Validates `ML-DSA-65` (+ transitional `Ed25519`) JWTs, `role == SYSTEM_ADMIN`, `mfa == true`, real-time revocation (`user.session.revoked`), CSRF, short idle session TTL, strict CSP (zero `unsafe-inline` scripts), and `Cache-Control: private, no-store`. Zero direct PostgreSQL, Kubernetes API, or Azure ARM credentials. |
| **`sysadmin-service`** (`services/sysadmin-service/`) | `sysadmin` (`snet-sysadmin`) | **Private / Non-Public** *(cluster-internal PQ mTLS gRPC only from `frontend-sysadmin`)* | Authoritative pure-Go (`CGO_ENABLED=0`, `distroless/static`) control-plane microservice owning column-encrypted **`sysadmin.*`** in PostgreSQL 19+ (`sslmode=verify-full`, least-privilege `sysadmin_app` role, `SYSADMIN_KEK_FILE` per [ADR-0024](ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md)), exposing `libs/proto/princesspink/sysadmin/v1` over PQ mTLS gRPC. Synchronously verifies `SYSTEM_ADMIN` + MFA (and fresh MFA step-up for Tier H) via `user-admin.AuthorizationService`, validates predefined actions against `ActionRegistry`, acquires `sysadmin.action_locks`, executes via `azure-sdk-for-go` / `client-go` / internal mTLS gRPC or dispatches ephemeral `sysadmin-azcli-runner` Jobs, sanitizes outputs, and writes immutable encrypted execution & audit records (`sysadmin.action_executions` + `user_admin.audit_logs`). |
| **`sysadmin-azcli-runner`** *(ephemeral `Job`)* | `sysadmin` (`snet-sysadmin`) | **Private / Non-Public** *(`0` idle replicas; short-lived Kubernetes `Job` only)* | Hardened, non-root ephemeral container combining the pinned, Trivy-scanned upstream Microsoft Azure CLI binary with a compiled pure-Go **`sysadmin-cli-wrapper`** entrypoint (`services/sysadmin-service/cmd/sysadmin-cli-wrapper`). Authenticates strictly with `id-princesspink-sysadmin-<env>` Workload Identity / mounted cert into an ephemeral `0700` `AZURE_CONFIG_DIR`, executes one compile-time predefined `az` command vector via `exec.CommandContext` (zero `/bin/sh`), writes structured JSON output, and exits cleanly (`ttlSecondsAfterFinished: 60`). |

#### Strict Public Edge Isolation (`ADR-0013` Preservation)
- **Public Azure Front Door & `frontend-gateway` (`snet-frontend`):** Unconditionally block `/admin/system` and `/admin/system/*` at the public edge—returning **`404 Not Found`** with zero route, zero redirect hint, and zero Azure NSG / `NetworkPolicy` path into `snet-sysadmin`.
- **Preservation of the 6-Page Public Webpage Allow-List:** The public internet surface remains strictly limited to the exact 6 pages (**Landing Page `/`, Imprint `/imprint`, Privacy Policy `/privacy`, Sign In `/auth/sign-in`, SignUp `/auth/sign-up`, Password Reset `/auth/password-reset`**). Even on the private `admin.internal.princesspink.<env>` hostname, zero technical administration pages or action catalogs are accessible before authenticating as `SYSTEM_ADMIN` with verified MFA (`303 See Other` → `/auth/sign-in` for HTML; `401 Unauthorized` for HTMX/JSON).
- **Optional Unified Private Admin Lockdown (`staging`/`prod`):** In hardened `staging`/`prod` deployments, operators may additionally configure Azure Front Door to block `/admin/website/*` and `/admin/users/*` publicly and route all three `SYSTEM_ADMIN` workspaces (`/admin/system/*`, `/admin/website/*`, `/admin/users/*`) exclusively through the private internal admin ingress (`admin.internal.princesspink.<env>`).

---

### 3. Authentication, Exclusive `SYSTEM_ADMIN` RBAC & Fresh MFA Step-Up (`ADR-0010`)

Every request to `frontend-sysadmin` and `sysadmin-service` undergoes four layers of identity and authorization enforcement:

1. **Private Login Wall & Exclusive `SYSTEM_ADMIN` Gate:**
   - Unauthenticated requests on `admin.internal.princesspink.<env>` receive `303 See Other` → `/auth/sign-in` (or `401 Unauthorized` for API/HTMX) with zero operational metadata leaked.
   - Authenticated `PLAYER`, `GAME_MASTER`, and `SCIENTIST` accounts receive **`403 Forbidden`** (`codes.PermissionDenied`) at both `frontend-sysadmin` and `sysadmin-service`, plus an immutable `SYSADMIN_ACCESS_DENIED` security event in `user_admin.audit_logs`.
   - `BOOTSTRAP_ONBOARDING_ONLY` sessions ([ADR-0017](ADR-0017-system-setup-and-bootstrap-process.md)) are rejected until initial password rotation and TOTP/WebAuthn MFA enrollment complete.
2. **Mandatory Cloud MFA & Synchronous `user-admin` Verification:**
   - `REQUIRE_ADMIN_MFA=true` is enforced fail-fast by `libs/config` in all cloud environments (`dev`, `staging`, `prod`).
   - `sysadmin-service` never trusts a cached JWT alone: every RPC invokes **`user-admin.AuthorizationService.AuthorizeAction`** synchronously over mTLS gRPC confirming `status == ACTIVE`, `role == SYSTEM_ADMIN`, `mfa_verified == true`, and session non-revocation.
3. **Hardened Admin Session Lifetimes:**
   - Technical admin sessions enforce a shorter inactivity timeout (default **15 minutes** idle, **4 hours** absolute max) than standard RPG sessions, bind `HttpOnly`, `Secure`, `SameSite=Strict` cookies strictly to the private admin hostname, enforce synchronizer-token CSRF protection on every `POST`, and emit `Cache-Control: private, no-store` + `Vary: Cookie, Authorization`.
4. **Fresh MFA Step-Up (`<= 5 min`) & Optional Two-Person Approval for Tier H Actions:**
   - All `HIGH_IMPACT_PROTECTED` (Tier H) actions require a **fresh TOTP/WebAuthn step-up verification (`mfa_verified_at >= NOW() - 5m`)**, explicit **typed target confirmation** (typing the exact environment/resource name), and a mandatory **incident/ticket rationale**.
   - In `prod`, deployments with `>= 2` provisioned `SYSTEM_ADMIN` accounts may enable `SYSADMIN_REQUIRE_DUAL_APPROVAL=true` so Tier H actions enter `AWAITING_APPROVAL` until a second distinct MFA-verified `SYSTEM_ADMIN` (`approved_by_admin_id != requested_by_admin_id`) approves execution.

---

### 4. Dedicated Azure Credentials & Least-Privilege Cloud RBAC

System Administration **uses its own dedicated Azure credentials**, completely isolated from both PrincessPink's application workloads and any administrator's personal Azure Portal account:

| Aspect | Architectural Specification |
| :--- | :--- |
| **Dedicated Azure Identity** | Dedicated Entra ID **User-Assigned Managed Identity** (`id-princesspink-sysadmin-<env>`) federated via **AKS Workload Identity** exclusively to the `sysadmin-service` and `sysadmin-azcli-runner` Kubernetes ServiceAccounts inside namespace `sysadmin` (`snet-sysadmin`). Zero static passwords or long-lived client secrets in pods or Git. |
| **Alternative Dedicated Service Principal Mode** | For deployments needing an independently rotatable Entra ID App Registration (e.g., cross-subscription diagnostics), `libs/config` supports a dedicated `SysAdminAzureConfig` (`SYSADMIN_AZURE_AUTH_MODE=workload_identity\|service_principal_cert`, `SYSADMIN_AZURE_TENANT_ID`, `SYSADMIN_AZURE_CLIENT_ID`, `SYSADMIN_AZURE_SUBSCRIPTION_ID`, `SYSADMIN_AZURE_RESOURCE_GROUP`, `SYSADMIN_AZURE_CLIENT_CERT_FILE` mounted from Azure Key Vault CSI and wrapped in `config.Secret`). Plaintext client-secret passwords (`CLIENT_SECRET`) are disallowed in `staging`/`prod`. |
| **Blast-Radius Scope** | Role assignments are scoped **strictly to `rg-princesspink-<env>`** (never subscription-wide or management-group-wide), using a dedicated custom Azure RBAC role: **`PrincessPink Technical SysAdmin Operator`**. |
| **Permitted Azure RBAC Actions** | Strictly the minimal actions backing the Predefined Action Catalog: AKS cluster/node-pool read & bounded scaling (`Microsoft.ContainerService/managedClusters/read`, `agentPools/read`, `agentPools/write` bounded by Azure Policy), PostgreSQL Flexible Server read/metrics/backup/non-destructive clone trigger (`Microsoft.DBforPostgreSQL/flexibleServers/read`, `backups/*`), Azure Monitor & Log Analytics read (`Microsoft.Insights/*`, `Microsoft.OperationalInsights/workspaces/query/read`), ACR tag/manifest read (`Microsoft.ContainerRegistry/registries/read`), Blob container metadata/policy read (`Microsoft.Storage/storageAccounts/blobServices/containers/read` — **zero Blob object-data read of Egg-Reserve files**), Key Vault certificate/key **metadata & rotation only** (`Key Vault Crypto/Certificates` officer scoped strictly to rotation keys — **zero secret-value `Get` on user MFA KEKs or DB passwords**), and Azure Front Door maintenance-route/cache-purge operations (`Microsoft.Cdn/profiles/afdEndpoints/purge/action`). |
| **Explicitly Denied Azure RBAC (`NotActions` / `NotDataActions`)** | Explicitly denies: `Microsoft.Authorization/roleAssignments/*` (no self-escalation), `Microsoft.Resources/subscriptions/resourceGroups/delete`, `Microsoft.DBforPostgreSQL/flexibleServers/delete`, `Microsoft.KeyVault/vaults/secrets/getSecret/action` (never reads raw secret values), `Microsoft.Storage/storageAccounts/blobServices/containers/blobs/read` & `delete` (never reads or deletes Egg-Reserve SQLite blobs), and `Microsoft.Network/virtualNetworks/*` / `networkSecurityGroups/write` (cannot weaken `ADR-0012` private subnets or open public IPs!). |
| **Dedicated Kubernetes RBAC** | Scoped ClusterRole (`princesspink-sysadmin-operator`) granting strictly: `get`/`list`/`watch` on `pods`, `pods/log`, `deployments`, `statefulsets`, `replicasets`, `events`, `hpa`, `nodes`, `certificates.cert-manager.io`; `patch` on `deployments` strictly for rolling restarts/rollbacks; `create`/`get`/`watch`/`delete` on `batch/v1` `jobs` **strictly inside namespace `sysadmin` and `setup-verify`**. Explicitly **forbids `pods/exec`, `pods/attach`, `pods/portforward`, `secrets` read (`get`/`list`), and `clusterrolebindings` write**! |
| **End-to-End Attribution** | Every Azure SDK and sandboxed `az` CLI request stamps `x-ms-client-request-id = <execution_uuid>` (UUIDv7) and links `azure_correlation_id` in `sysadmin.action_executions` + `user_admin.audit_logs` to the exact `SYSTEM_ADMIN` `user_uuid`, ensuring every Azure Activity Log entry traces back 1:1 to a specific authenticated PrincessPink admin session and rationale. |
| **Local Development Safety (`ENVIRONMENT=local`)** | In `ENVIRONMENT=local`, `SYSADMIN_AZURE_PROVIDER` defaults to `local_mock` (or local Docker/Compose inspector) so developer laptops never authenticate against cloud Azure subscriptions; `libs/config` fails fast if `local_mock` is configured in `dev`, `staging`, or `prod`. |

---

### 5. Hybrid Pure-Go Azure SDK First + Sandboxed Ephemeral Azure CLI (`az`) Execution (`ADR-0011`)

PrincessPink retains **Go 1.27+ as its sole application programming language** ([ADR-0011](ADR-0011-go-as-sole-programming-language.md)) while cleanly fulfilling the requirement that System Administration *may in part use Azure CLI*:

1. **Primary Execution Path — Pure-Go SDKs & Internal mTLS gRPC (~90% of Actions):**
   - `frontend-sysadmin` and `sysadmin-service` are 100% pure Go (`CGO_ENABLED=0`, `-trimpath`, non-root `distroless/static`, zero shell, zero Python runtime in the serving pods).
   - In-cluster Kubernetes operations use **`k8s.io/client-go`** over the Private AKS API Server.
   - Standard Azure management operations (metrics, AKS cluster/node-pool metadata & bounded scaling, ACR image inventory, Key Vault metadata/expiry, Blob container compliance checks, Front Door cache purge) use the official **Azure SDK for Go (`github.com/Azure/azure-sdk-for-go/sdk/...` + `azidentity`)**.
   - Game-platform operational controls call PrincessPink microservices over mandatory **mTLS gRPC** (`user-admin`, `eco-orchestrator`, `website-service`, `chat-world-registry`, `sim-clock`, `stats-aggregator`).
2. **Targeted Azure CLI (`az`) Execution Path — Sandboxed Ephemeral `sysadmin-azcli-runner` Job:**
   - Used strictly for the narrow set of predefined Azure operations where the official Microsoft **Azure CLI (`az`)** offers higher-level, battle-tested orchestration or command parity not cleanly available in low-level ARM SDK calls (for example: `az postgres flexible-server backup create` / non-destructive PITR clone orchestration, `az aks get-upgrades` / AKS operational recipes, `az monitor` KQL diagnostic snapshots, or `az afd endpoint purge` verification).
   - **Zero Polyglot Application Code ([ADR-0011](ADR-0011-go-as-sole-programming-language.md) §3 Compliance):** PrincessPink writes **zero** Python or Bash application code. Invoking the pinned, Trivy-scanned upstream Microsoft vendor CLI binary (`/usr/bin/az`) inside an isolated operational Job—wrapped by our compiled Go `sysadmin-cli-wrapper` binary—is a **declarative vendor CLI invocation** equivalent to running `kubectl`, `helm`, `terraform`, or `trivy`.
   - **Anti-Injection & Hardening Contract for `sysadmin-azcli-runner`:**
     - `sysadmin-cli-wrapper` accepts **only** `--execution-id=<uuidv7>` and `--action-id=<enum>` plus typed, pre-validated parameters passed via a read-only ConfigMap/input file (never raw command strings).
     - `sysadmin-cli-wrapper` maps `action_id` through a **compile-time Go switch table** to a fixed `[]string` argument vector (e.g., `[]string{"postgres", "flexible-server", "backup", "create", "--resource-group", cfg.RG, "--name", cfg.PGServer, "--backup-name", safeBackupName, "--output", "json"}`) and executes `exec.CommandContext(ctx, "/usr/bin/az", argv...)` directly—**NEVER invoking `/bin/sh -c`**, **NEVER concatenating shell strings**, and **rejecting any parameter containing shell metacharacters or starting with `-`** (preventing flag injection).
     - Authenticates strictly via `az login --federated-token ...` (AKS Workload Identity OIDC projected token) or mounted certificate into an ephemeral `emptyDir` `AZURE_CONFIG_DIR` (`0700`) with `AZURE_CORE_COLLECT_TELEMETRY=no`, `AZURE_CORE_ONLY_SHOW_ERRORS=true`, `--output json`, a hard wall-clock timeout (default `3m`, max `15m`), non-root UID, dropped Linux capabilities (`ALL`), read-only root filesystem, and strict JSON output sanitization (redacting any token/connection-string fields before persisting `result_summary`).

---

### 6. Predefined Action Catalog, Risk Tiers & Frequently Needed Operations

All actions exposed in Technical System Administration belong to a closed, versioned catalog (`libs/proto/princesspink/sysadmin/v1`) classified into three explicit risk tiers:

| Risk Tier | Code | Guardrails Required | Typical Latency |
| :--- | :--- | :--- | :--- |
| **Tier R — Read-Only Inspection** | `READ_ONLY` | Authenticated `SYSTEM_ADMIN` + MFA session + synchronous `user-admin` check | `< 2 s` |
| **Tier M — Standard Operational Mutation** | `OPERATIONAL_MUTATION` | Tier R + Confirmation Drawer + Mandatory Rationale + Target Concurrency Lock (`sysadmin.action_locks`) + Audit Log | `2–60 s` |
| **Tier H — High-Impact Protected Mutation** | `HIGH_IMPACT_PROTECTED` | Tier M + **Fresh MFA Step-Up (`<= 5 min`)** + **Typed Target Confirmation** + Optional Two-Person Approval (`prod`) | `10 s–15 m` |

#### Frequently Needed Predefined Actions Catalog

| Operational Domain | Predefined Action (`action_id`) | Risk Tier | Execution Backend | Summary & Safety Bounds |
| :--- | :--- | :--- | :--- | :--- |
| **1. Workloads, Subnets & Releases** | `CLUSTER_HEALTH_OVERVIEW` | `READ_ONLY` | `K8S_CLIENT_GO` + `GO_AZURE_SDK` | Live status of all 14 namespaces/private subnets (`ADR-0012`), pod readiness, semantic `VERSION` tags, restart counts, and HPA status. |
| | `WORKLOAD_LOGS_INSPECT` | `READ_ONLY` | `K8S_CLIENT_GO` | Fetches bounded last `N <= 500` structured JSON log lines filtered by namespace, service, log level, `trace_id`, or `correlation_id` (already PII-redacted via `libs/logging`). |
| | `WORKLOAD_ROLLING_RESTART` | `OPERATIONAL_MUTATION` | `K8S_CLIENT_GO` | Triggers zero-downtime rolling restart of a single allow-listed microservice (`Deployment` annotation patch respecting `PodDisruptionBudget`). |
| | `WORKLOAD_ROLLBACK_PREVIOUS` | `OPERATIONAL_MUTATION` | `K8S_CLIENT_GO` | Rolls a single microservice Deployment back to its immediately preceding healthy ReplicaSet revision after a faulty rollout. |
| | `ACR_IMAGE_VERSION_INVENTORY` | `READ_ONLY` | `GO_AZURE_SDK` | Lists deployed vs. available signed container tags (`<service>:<VERSION>`) and latest Trivy compliance metadata in private ACR. |
| | `AKS_UPGRADES_AND_POOLS_STATUS` | `READ_ONLY` | `SANDBOXED_AZ_CLI_JOB` / `GO_AZURE_SDK` | Displays AKS Kubernetes version, available patch upgrades (`az aks get-upgrades`), and per-namespace node-pool VM counts & Ephemeral OS Disk status. |
| | `AKS_NODEPOOL_SCALE_OVERRIDE` | `HIGH_IMPACT_PROTECTED` | `GO_AZURE_SDK` | Adjusts a per-namespace node pool's `minCount`/`maxCount` strictly within IaC-defined safety bounds (e.g., pre-scaling `np-character-sheet` for a tournament). |
| **2. Eco Modus & Cost Control (`ADR-0018`)** | `ECO_STATUS_OVERVIEW` | `READ_ONLY` | `INTERNAL_GRPC` (`eco-orchestrator`) | Real-time tier states (`SLEEPING`..`READY`), active non-PII session counts by role, `running_group_clocks_count`, wake latency SLOs, and cumulative sleep savings. |
| | `ECO_PROFILE_SWITCH` | `OPERATIONAL_MUTATION` | `INTERNAL_GRPC` (`user-admin.EcoPolicyService`) | Switches Eco Modus between `OFF`, `BALANCED`, and `DEEP_ECO` (audited `RETURNING OLD, NEW`, broadcast via `eco.config.updated`). |
| | `ECO_TIER_PIN_AWAKE` / `ECO_TIER_UNPIN` | `OPERATIONAL_MUTATION` | `INTERNAL_GRPC` (`user-admin.EcoPolicyService`) | Pins an on-demand tier (`statistics`, `gameplay-sheets`, `chat`, `simulation-control`, `simulation-workers`) awake with mandatory auto-expiry TTL (`15m–24h`) for scheduled classes/events, or unpins early. |
| | `ECO_COOLDOWNS_UPDATE` | `OPERATIONAL_MUTATION` | `INTERNAL_GRPC` (`user-admin.EcoPolicyService`) | Tunes bounded per-tier idle/logout cooldown durations within validated min/max guardrails. |
| | `STATS_INGESTOR_SOLO_DRAIN` | `OPERATIONAL_MUTATION` | `INTERNAL_GRPC` (`eco-orchestrator`) | Wakes strictly `stats-ingestor` to drain pending `SIMULATION_LIFECYCLE` lag into `stats.*` and return to `0` without waking `frontend-science`. |
| **3. PostgreSQL 19+, Backups & SQLite Storage** | `POSTGRES_HEALTH_AND_MIGRATIONS` | `READ_ONLY` | `GO_AZURE_SDK` + Parameterized Health Probe | Displays PostgreSQL 19+ version, `sslmode=verify-full`, `io_method != io_uring`, CPU/storage/PgBouncer pool utilization, and `<schema>.schema_migrations` ledger across all 8 schemas. |
| | `POSTGRES_BACKUPS_LIST` | `READ_ONLY` | `GO_AZURE_SDK` / `SANDBOXED_AZ_CLI_JOB` | Lists automated backups and earliest/latest PITR restore window on Azure Flexible Server. |
| | `POSTGRES_ONDEMAND_BACKUP_CREATE` | `OPERATIONAL_MUTATION` | `SANDBOXED_AZ_CLI_JOB` | Triggers an immediate named on-demand backup (`az postgres flexible-server backup create`) before planned upgrades or schema migrations. |
| | `POSTGRES_PITR_CLONE_PREPARE` | `HIGH_IMPACT_PROTECTED` | `SANDBOXED_AZ_CLI_JOB` | Restores a selected PITR timestamp to a **new, isolated non-production recovery server** (`pg-princesspink-pitr-<timestamp>`) for verification/DR—**never overwriting live production in place**. |
| | `SQLITE_AND_BLOB_STORAGE_AUDIT` | `READ_ONLY` | `GO_AZURE_SDK` + `INTERNAL_GRPC` | Verifies read-only scientific SQLite `ML-DSA-65` + `SHA-384` manifest and `dataset_metadata.scientific_sources` parity across `sim-*` / `attr-*`, confirms `egg-reserves` Blob container retains its **zero-auto-delete** protection policy, and reports `ejaculation-cohorts` TTL cleanup health (zero individual file contents read). |
| **4. Messaging, TLS, Keys & Edge** | `NATS_JETSTREAM_HEALTH` | `READ_ONLY` | NATS TLS Management API | Displays cluster peer health and stream/consumer pending lag across `USERS_GOVERNANCE`, `WEBSITE_EVENTS`, `CHAT_*`, `SIMULATION_LIFECYCLE`, `STATISTICS_EVENTS`, `SYSADMIN_EVENTS`, and `ECO_STATE` KV (metadata only, zero message bodies). |
| | `NATS_STREAM_RECONCILE` | `OPERATIONAL_MUTATION` | NATS TLS Management API | Re-runs idempotent declarative JetStream stream/retention reconciliation (matching Stage 3 setup) to recover drifted limits without losing data. |
| | `CERTS_AND_KEYS_EXPIRY_OVERVIEW` | `READ_ONLY` | `GO_AZURE_SDK` + `K8S_CLIENT_GO` | Displays expiry dates and key-version ages for `cert-manager` mTLS certs, Azure Front Door TLS cert, ML-DSA-65 (+ transitional Ed25519) JWT signing `kid`s, and `STATS_HMAC_PEPPER` key version (**zero secret values displayed**). |
| | `JWT_SIGNING_KEY_ROTATE` | `OPERATIONAL_MUTATION` | `GO_AZURE_SDK` + `INTERNAL_GRPC` (`user-admin`) | Executes zero-downtime ML-DSA-65 (+ transitional Ed25519) JWT signing-key rotation in Key Vault with `>= 2x` access-JWT TTL JWKS overlap ([ADR-0010](ADR-0010-user-admin-auth-rbac-and-group-management.md)). |
| | `EDGE_STATIC_CACHE_PURGE` | `OPERATIONAL_MUTATION` | `GO_AZURE_SDK` | Purges Azure Front Door edge cache strictly for `/`, `/imprint`, and `/privacy` after urgent legal updates. |
| | `STAGE8_SETUP_VERIFY_RUN` | `OPERATIONAL_MUTATION` | `K8S_CLIENT_GO` (`Job`) | Runs the non-destructive Stage 8 `setup-verify` assertion suite ([ADR-0017](ADR-0017-system-setup-and-bootstrap-process.md)) on demand and renders a pass/fail security compliance report (6-page allow-list, login wall, sealed `system_state`, TLS/mTLS, PG 19+). |
| | `EDGE_MAINTENANCE_MODE_TOGGLE` | `HIGH_IMPACT_PROTECTED` | `GO_AZURE_SDK` / `INTERNAL_GRPC` | Toggles a planned-maintenance banner/hold on Azure Front Door (serving a clean zero-violence/zero-nudity maintenance page while keeping private `admin.internal.*` operational). |
| **5. Platform Game Ops (Non-Gameplay)** | `WORLD_CHAT_SERVER_MANAGE` | `OPERATIONAL_MUTATION` | `INTERNAL_GRPC` (`chat-world-registry`) | Lists realms, creates/updates World Chat Server capacity/category, or gracefully transitions a realm `ONLINE` ↔ `DRAINING` ↔ `MAINTENANCE` ([ADR-0002](ADR-0002-world-chat-microservices-and-server-selection.md))—zero access to chat message bodies. |
| | `WEBSITE_SNAPSHOTS_REFRESH` | `OPERATIONAL_MUTATION` | `INTERNAL_GRPC` (`website-service`) | Triggers an immediate bounded refresh of `website.service_result_snapshots` for authenticated `/portal/*` dashboards. |
| | `SIM_CLOCK_MAINTENANCE_FREEZE` | `HIGH_IMPACT_PROTECTED` | `INTERNAL_GRPC` (`sim-clock`) | Temporarily freezes/resumes all `RUNNING` Group clocks **strictly for planned database/cluster maintenance windows** with automatic GM notification and immutable audit trail (never mutating character attributes or starting simulations). |
| | `BREAK_GLASS_MFA_RECOVER_INIT` | `HIGH_IMPACT_PROTECTED` | `K8S_CLIENT_GO` (`Job` in `snet-user-admin`) | Dispatches the audited `user-admin admin-recover-mfa` break-glass Job ([ADR-0017](ADR-0017-system-setup-and-bootstrap-process.md)) strictly with dual-admin approval when another admin permanently loses MFA + recovery codes. |

#### Explicitly Forbidden / Permanently Out-of-Catalog Operations
Even an MFA-verified `SYSTEM_ADMIN` inside `frontend-sysadmin` is **structurally incapable** of:
- Executing arbitrary shell commands, `az ...` free-text commands, `kubectl exec`, or ad-hoc SQL queries.
- Reading or mutating Player emails/passwords/MFA secrets, private Group Chats, 1-to-1 Direct Messages, individual Character Sheets, diploid DNA, or Egg-Reserve SQLite oocytes.
- Starting any reproduction simulation (`GROUP` or `PLAYER_STANDALONE`), joining or managing a Group, owning characters, or accessing `/science/*`.
- Modifying or deleting immutable ledgers (`user_admin.audit_logs`, `sysadmin.action_executions`, `character_registry.character_attribute_history`, `user_admin.system_state` bootstrap columns, or `website.pages` `PUBLIC`-scope `CHECK`).
- Deleting production Azure Resource Groups, PostgreSQL servers, Key Vaults, `egg-reserves` Blob containers, or weakening `ADR-0012` NSG/TLS policies.

---

### 7. Technical System Administration Frontend UI/UX Design (`frontend-sysadmin`)

`frontend-sysadmin` (`services/frontend-sysadmin/`) delivers a dedicated, modern, high-contrast **Operations Command-Center UI/UX** built 100% in pure Go (**Gin** + `html/template` / `templ` + progressive **HTMX** + server-rendered inline **SVG** charts—zero Node.js/TypeScript build chain, zero `unsafe-inline` scripts, strict CSP, `Cache-Control: private, no-store`, WCAG AA keyboard & screen-reader accessibility, and persistent global legal footer `/imprint` & `/privacy`):

- **Visual Identity & Safety-First Design Language:**
  - Deliberately distinct from the tabletop-parchment aesthetic of `frontend-sheets` and the research-laboratory aesthetic of `frontend-science`, adopting a crisp, low-glare slate/graphite operational palette with colorblind-safe semantic status tokens (Healthy / Degraded / Waking / Sleeping / Critical) and explicit text + icon badges (never color alone).
  - **Persistent Top Environment & Safety Ribbon:** Anchored across every page showing the environment badge (`LOCAL` gray, `DEV` blue, `STAGING` amber, **`PROD` high-contrast crimson warning pill**), active Eco Modus profile badge, Maintenance Mode status, authenticated `SYSTEM_ADMIN` identity + MFA expiry countdown, and Azure Identity (`id-princesspink-sysadmin-<env>`) connection indicator—preventing accidental `prod` operations.
- **Unified `SYSTEM_ADMIN` Navigation Rail:**
  Unites all administrative duties into one seamless console without forcing operators to hunt across disconnected URLs:
  1. **Operations Overview (`/admin/system`):** System-wide health summary cards (14-subnet AKS health, Eco Modus profile & tier matrix, PostgreSQL 19+ & latest backup age, NATS JetStream lag, TLS/JWT expiry watch), a **Quick Frequent Actions** strip (e.g., *Run Stage 8 Verify*, *Switch Eco Profile*, *Trigger On-Demand DB Backup*, *Refresh Portal Snapshots*), and a live HTMX-updating feed of recent executions.
  2. **Workloads & Logs (`/admin/system/workloads`):** Grouped 1:1 by Kubernetes namespace & private subnet (`frontend`, `website`, `user-admin`, `chat`, `character-sheet`, `simulation`, `statistics`, `messaging`, `observability`, `sysadmin`) showing per-service `VERSION`, ready/desired replicas, HPA state, one-click **Rolling Restart** / **Rollback** drawers, and a structured JSON log filter panel (`service`, `level`, `trace_id`, `correlation_id`).
  3. **Eco Modus & Scaling (`/admin/system/eco`):** Interactive tier status board (`Tier 0` through `Tier 4B`), Profile Switcher (`OFF` / `BALANCED` / `DEEP_ECO`), Timed **Pin Tier Awake** scheduler with auto-expiry countdowns, solo `stats-ingestor` drain button, and pure-Go inline SVG tier-sleep / cost-savings timeline chart.
  4. **Database, Backups & SQLite Storage (`/admin/system/storage`):** PostgreSQL 19+ health & PgBouncer saturation bar, 8-schema migration version table, automated backup & PITR timeline, one-click **On-Demand Backup**, guided **Non-Destructive PITR Clone** wizard, and SQLite reference SHA-256 & `egg-reserves` archive-protection status cards.
  5. **Messaging, Security & Verification (`/admin/system/platform`):** NATS JetStream stream/consumer lag table, Key Vault / TLS / Ed25519 `kid` expiry countdown cards, zero-downtime **JWT Key Rotation** wizard, **Edge Maintenance Mode** switch, **Front Door Static Cache Purge**, and interactive **Stage 8 `setup-verify`** runner displaying live pass/fail assertion cards.
  6. **World Chat & Clock Maintenance (`/admin/system/game-ops`):** World Chat Server lifecycle table (`ONLINE` / `DRAINING` / `MAINTENANCE` switcher + add/edit realm drawer) and planned-maintenance global `sim-clock` freeze/resume panel showing active Group clock counts.
  7. **Action Runbook History & Audit (`/admin/system/audit`):** Filterable immutable history of every predefined execution (`execution_id`, `action_id`, risk badge, backend [`GO_AZURE_SDK` / `K8S_CLIENT_GO` / `INTERNAL_GRPC` / `SANDBOXED_AZ_CLI_JOB`], actor `user_uuid`, rationale, `azure_correlation_id`, duration, and expandable sanitized JSON result).
  8. **Unified Cross-Links:** Direct persistent navigation items to **Static Website Editorial (`/admin/website/*`)** ([ADR-0013](ADR-0013-static-website-service-and-public-results-presentation.md)), **Scientific Research Change-Request Triage (`/admin/science-requests*`, Phase 4)** ([ADR-0015](ADR-0015-scientific-access-role-and-biology-statistics-microservices.md), [`docs/BIOLOGY_SCIENTIST_GUIDE.md`](../BIOLOGY_SCIENTIST_GUIDE.md)), and **User & Role Governance (`/admin/users/*`)** ([ADR-0010](ADR-0010-user-admin-auth-rbac-and-group-management.md)).
- **Interactive Guardrail & Execution UX:**
  - Every action card surfaces its **Risk Tier badge**, **Backend badge**, **Target Scope**, and **Pre-Check Summary** before submission.
  - **Tier M** actions open a clean HTMX confirmation drawer requiring a non-empty rationale; **Tier H** actions add an inline **Fresh MFA Step-Up** prompt and **Typed Target Confirmation** input before enabling the Submit button.
  - Long-running actions (e.g., on-demand DB backup, PITR clone preparation, Stage 8 `setup-verify`, or sandboxed `az` CLI Jobs) transition smoothly to a live HTMX status panel (`hx-get="/admin/system/executions/:id/status"`, `hx-trigger="every 2s"`) with a `<noscript>` refresh fallback, showing step-by-step progress (`QUEUED` → `RUNNING` → `SUCCEEDED` / `FAILED`) and sanitized structured output upon completion.

---

### 8. PostgreSQL 19+ Persistence (`sysadmin.*`), Concurrency Locking & Auditing

`sysadmin-service` owns the isolated **`sysadmin.*`** schema in PostgreSQL 19+ ([ADR-0001](ADR-0001-minimum-postgresql-version.md), `pgx/v5`, `sslmode=verify-full` over `snet-postgresql`, native `uuidv7()` primary keys, separate `sysadmin_migrator` [DDL Jobs] and `sysadmin_app` [DML pods] roles with **strictly ZERO privileges on `user_admin.*`, `character_registry.*`, `chat.*`, `website.*`, `gamification.*`, `sim_clock.*`, or `stats.*`**):

| Table | Key Columns & Constraints | Purpose |
| :--- | :--- | :--- |
| **`sysadmin.action_executions`** | `id` (`uuidv7()` PK), `action_id` (`TEXT NOT NULL`), `risk_tier` (`READ_ONLY` \| `OPERATIONAL_MUTATION` \| `HIGH_IMPACT_PROTECTED`), `executor_backend` (`GO_AZURE_SDK` \| `K8S_CLIENT_GO` \| `INTERNAL_GRPC` \| `SANDBOXED_AZ_CLI_JOB`), `target_namespace` (`TEXT`), `target_resource` (`TEXT`), `parameters` (`JSONB NOT NULL`, pre-validated/redacted), `rationale` (`TEXT NOT NULL`), `requested_by_admin_id` (`UUID NOT NULL`), `approved_by_admin_id` (nullable `UUID`, `CHECK (approved_by_admin_id IS NULL OR approved_by_admin_id <> requested_by_admin_id)`), `mfa_step_up_verified_at` (nullable `TIMESTAMPTZ`), `azure_correlation_id` (`UUID NOT NULL`), `status` (`QUEUED` \| `AWAITING_APPROVAL` \| `RUNNING` \| `SUCCEEDED` \| `FAILED` \| `CANCELLED` \| `TIMED_OUT`), `result_summary` (`JSONB`), `error_code` (nullable `TEXT`), `service_version` (`TEXT NOT NULL`), `started_at`, `finished_at`, `created_at` | Immutable operational execution ledger (`REVOKE DELETE` from `sysadmin_app` + `BEFORE UPDATE` trigger sealing terminal states `SUCCEEDED`/`FAILED`/`CANCELLED`/`TIMED_OUT` so history can never be altered). |
| **`sysadmin.action_locks`** | `lock_key` (`TEXT PRIMARY KEY`), `execution_id` (`UUID NOT NULL` FK → `action_executions.id`), `acquired_by_admin_id` (`UUID NOT NULL`), `acquired_at` (`TIMESTAMPTZ`), `expires_at` (`TIMESTAMPTZ NOT NULL`) | Distributed concurrency lock preventing overlapping conflicting mutations on the same target (e.g., concurrent rollbacks on the same Deployment or concurrent PITR clones). |
| **`sysadmin.outbox_events`** | `id` (`uuidv7()` PK), `subject`, `payload` (`BYTEA`), `headers` (`JSONB`), `created_at`, `published_at` (nullable) | Transactional outbox reliably publishing `sysadmin.action.requested`, `sysadmin.action.completed`, `sysadmin.action.failed`, and `sysadmin.maintenance.toggled` onto NATS JetStream stream **`SYSADMIN_EVENTS`** (`sysadmin.>`). |

Every mutating action (`OPERATIONAL_MUTATION` and `HIGH_IMPACT_PROTECTED`) additionally writes a correlated immutable entry (`correlation_id = execution_id`, `azure_correlation_id`, `action_id`, `target_resource`, `rationale`) into `user_admin.audit_logs` via `user-admin` mTLS gRPC so all security governance audits remain centrally queryable.

---

### 9. End-to-End Private Access & Predefined Action Execution Flows

#### Private Network Boundary vs. Public Edge

```mermaid
flowchart TB
    PublicUser[Public Browser / Visitor, Player, GM, Scientist] -->|HTTPS / wss TLS 1.3| AFD[Azure Front Door Public Edge]
    AFD -->|Allows ONLY 6 public pages + user routes - Returns 404 on /admin/system*| SubIngress[snet-ingress -> snet-frontend]

    AdminOp[System Administrator on Private VPN / ExpressRoute / Azure Bastion] -->|HTTPS TLS 1.3 - Private DNS admin.internal.*| PrivILB[Private Internal Load Balancer - Zero Public IP]

    subgraph SubSysAdmin["Private Subnet: snet-sysadmin (Namespace: sysadmin - Zero Inbound from Public Edge)"]
        SysUI[frontend-sysadmin\nGo + Gin + HTMX UI/UX\nLogin Wall + SYSTEM_ADMIN + MFA]
        SysSvc[sysadmin-service\nGo Control Plane\nClosed ActionRegistry\nclient-go + azure-sdk-for-go]
        AzJob[sysadmin-azcli-runner\nEphemeral K8s Job - 0 Idle Pods\nGo sysadmin-cli-wrapper -> /usr/bin/az\nDedicated Workload Identity]
    end

    PrivILB -->|TLS 1.3 / mTLS| SysUI
    SysUI -->|mTLS gRPC| SysSvc
    SysSvc -.->|Dispatches strictly for targeted CLI actions| AzJob
    SysSvc -->|mTLS gRPC Auth + Audit + Eco| UserAdmin[snet-user-admin & snet-observability]
    SysSvc -->|mTLS gRPC Non-Gameplay Ops| PlatformSvcs[snet-website, snet-chat registry, snet-simulation clock, snet-messaging]
    SysSvc -->|TLS 1.3 verify-full - sysadmin.* ONLY| PG[(snet-postgresql\nPostgreSQL 19+)]
    SysSvc -->|TLS 1.3 Dedicated Azure Identity| AzureAPI[Private AKS API + Private Endpoints + Azure ARM TLS 1.3]
    AzJob -->|TLS 1.3 Dedicated Azure Identity| AzureAPI
```

#### High-Impact Predefined Action Execution Sequence (Including Sandboxed `az` CLI Job)

```mermaid
sequenceDiagram
    participant Admin as SYSTEM_ADMIN Browser (Private VPN / Bastion)
    participant SysUI as frontend-sysadmin (snet-sysadmin)
    participant SysSvc as sysadmin-service (snet-sysadmin)
    participant UA as user-admin (snet-user-admin)
    participant PG as PostgreSQL 19+ (sysadmin.*)
    participant AzJob as sysadmin-azcli-runner Job (snet-sysadmin)
    participant Azure as Microsoft Azure ARM (id-princesspink-sysadmin-env)

    Admin->>SysUI: POST /admin/system/actions/execute (action_id=POSTGRES_ONDEMAND_BACKUP_CREATE, rationale, CSRF)
    SysUI->>SysUI: Validate private session cookie, ML-DSA-65 JWT role equals SYSTEM_ADMIN, mfa equals true
    SysUI->>SysSvc: gRPC ExecutePredefinedAction(action_id, typed_params, rationale) (mTLS)
    SysSvc->>UA: gRPC AuthorizeAction(user_id, role=SYSTEM_ADMIN, require_mfa=true, fresh_step_up_if_tier_H)
    UA-->>SysSvc: Authorized (or PermissionDenied -> HTTP 403 + audit_log)
    SysSvc->>SysSvc: Lookup ActionRegistry - validate allow-listed enum/UUID params (reject arbitrary flags)
    SysSvc->>PG: Acquire sysadmin.action_locks + INSERT sysadmin.action_executions (status=RUNNING, uuidv7)
    SysSvc->>UA: Record immutable audit_logs entry (correlation_id=execution_id)

    alt Pure-Go Azure SDK / client-go / Internal mTLS gRPC Action
        SysSvc->>Azure: Execute via azure-sdk-for-go with id-princesspink-sysadmin-env (x-ms-client-request-id=execution_id)
        Azure-->>SysSvc: Structured typed response
    else Targeted Predefined Azure CLI Action
        SysSvc->>AzJob: Create ephemeral K8s Job in snet-sysadmin (ServiceAccount=id-princesspink-sysadmin-env)
        AzJob->>AzJob: Go sysadmin-cli-wrapper authenticates via Workload Identity into ephemeral 0700 AZURE_CONFIG_DIR
        AzJob->>Azure: exec.CommandContext("/usr/bin/az", fixedArgv..., "--output", "json") [Zero /bin/sh]
        Azure-->>AzJob: JSON result (correlated via x-ms-client-request-id)
        AzJob-->>SysSvc: Sanitized JSON summary + exit code 0 (ephemeral pod exits & cleans up)
    end

    SysSvc->>PG: Seal sysadmin.action_executions (status=SUCCEEDED, result_summary) + release lock + outbox event
    SysSvc-->>SysUI: Execution status & sanitized summary
    SysUI-->>Admin: Render live HTMX completion card (Cache-Control private, no-store)
```

---

### 10. Eco Modus Compatibility, Local Parity & Phased Delivery Alignment

- **Eco Modus Resilience ([ADR-0018](ADR-0018-eco-modus-on-demand-microservice-activation.md)):**
  - In `staging`/`prod`, **`frontend-sysadmin`** and **`sysadmin-service`** run as ultra-lightweight pure-Go binaries (`~15–25 MB` `distroless/static`, `1` replica in `snet-sysadmin` as an Always-On Emergency Control Plane) so `SYSTEM_ADMIN` can always diagnose incidents, toggle Eco Modus profiles, or unstick KEDA even if the autoscaler itself is degraded.
  - Meanwhile, **`sysadmin-azcli-runner`** runs **strictly as an ephemeral Kubernetes `Job` (`0` idle pods, `0` idle RAM/CPU)**, and in non-production cloud `dev` environments operators may optionally place `np-sysadmin` under Eco Modus scale-to-zero (`user.session.started{role=SYSTEM_ADMIN}`).
- **Local Development Parity (`ENVIRONMENT=local`):**
  - Contributors test the complete `frontend-sysadmin` UI/UX, login wall, `SYSTEM_ADMIN` RBAC, MFA step-up flows, `ActionRegistry` validation, concurrency locks, and PostgreSQL 19+ `sysadmin.*` migrations locally on Linux loopback (`127.0.0.1`) using the `local_mock` / local Docker-adapter backend—never needing Azure subscriptions or real cloud credentials for unit or Testcontainers integration tests.
- **Phased Implementation Alignment ([`docs/ROADMAP.md`](../ROADMAP.md)):**

| Roadmap Phase | Technical System Administration Deliverable |
| :--- | :--- |
| **Phase 0 *(Done)*** | Accept `ADR-0016` and reconcile `docs/Concept.md`, `docs/ROADMAP.md`, `docs/SETUP.md`, `AGENTS.md`, `README.md`, `SECURITY.md`, `CONTRIBUTING.md`, and cross-referenced ADRs. |
| **Phase 1 — Platform Foundation** | Add `SysAdminAzureConfig` (`libs/config`), `princesspink/sysadmin/v1` contracts (`libs/proto`), `princesspink_sysadmin_*` low-cardinality metrics (`libs/telemetry`), and fresh MFA step-up timestamp verification (`mfa_verified_at`) + `SYSADMIN_*` actions in `user-admin.AuthorizationService`. |
| **Phase 2 — Frontend & Governance MVP** | Keep `/admin/website/*` and `/admin/users/*` operational on `frontend-website` using shared Go admin UI templates/tokens, and enforce `frontend-gateway` `404` blocking on `/admin/system/*` from day one. |
| **Phase 5 — Production Hardening on Azure AKS** | Provision private subnet `snet-sysadmin` (namespace `sysadmin`, Private Internal Load Balancer, custom RG-scoped Azure RBAC role `PrincessPink Technical SysAdmin Operator`, dedicated `id-princesspink-sysadmin-<env>` Managed Identity, and scoped Kubernetes RBAC), deploy `services/frontend-sysadmin/`, `services/sysadmin-service/`, and ephemeral `sysadmin-azcli-runner` Jobs, integrate `/admin/system/eco` with `eco-orchestrator`, verify Stage 8 `setup-verify` & penetration tests, and document operational procedures in the **SysAdmin Guide (`#38`)** and `docs/runbooks/`. |

---

## Options Considered

| Option | Description | Evaluation |
| :--- | :--- | :--- |
| **1. Dedicated Private `sysadmin` Namespace (`snet-sysadmin`) with Pure-Go `frontend-sysadmin` + `sysadmin-service`, Closed Predefined Action Catalog, Dedicated Azure Identity, Pure-Go Azure SDK First & Sandboxed Ephemeral `az` CLI Job** | Isolate Technical System Administration completely off the public internet behind a Private Internal Load Balancer + login wall + `SYSTEM_ADMIN` MFA/step-up; use a dedicated RG-scoped Azure identity (`id-princesspink-sysadmin-<env>`); execute primary actions via pure-Go `azure-sdk-for-go` / `client-go` / mTLS gRPC and targeted Azure CLI actions via a zero-shell ephemeral `sysadmin-azcli-runner` Job. | **Selected.** Eliminates Azure Portal dependency for routine operations, satisfies every requirement of `#13` (predefined frequent actions, optional Azure CLI with own Azure credentials, dedicated frontend UI/UX, private & post-login `SYSTEM_ADMIN` only), upholds Go-only application code (`ADR-0011`), reinforces 1:1 private-subnet isolation (`ADR-0012`), preserves the 6-page public allow-list (`ADR-0013`), and provides end-to-end auditability (`ADR-0010`). |
| **2. Direct Microsoft Azure Portal (`portal.azure.com`) + Local Operator `kubectl`/`az` Terminals Only** | Require System Administrators to log into the Azure Console and run manual CLI commands for all technical administration. | **Rejected.** Directly contradicts the requirement to administer the game technically without logging into the Azure console; forces broad personal Azure privileges, fragments workflows across Azure blades and internal PrincessPink services, and lacks game-aware predefined guardrails and unified execution history. |
| **3. Persistent Web-Based Shell / Arbitrary `az` & `kubectl` Command Runner Inside `frontend-website`** | Embed a web terminal or free-text Azure CLI command box inside the public-facing `frontend-website` pod with broad Azure Contributor credentials. | **Rejected.** Severe security anti-pattern: exposes a remote-code-execution (RCE) / command-injection surface on an internet-reachable frontend subnet (`snet-frontend`), violates `ADR-0012` subnet isolation, violates predefined-only operations, introduces heavy non-distroless Python/Bash runtimes into persistent frontend pods, and threatens player/PII confidentiality. |
| **4. Pure-Azure-CLI-Only Persistent Backend Pod (No Pure-Go Azure SDK)** | Build `sysadmin-service` as a long-running container bundling the full Python-based Azure CLI + shell and shelling out for every single read and write operation. | **Rejected.** Bloats the always-on container image (~700 MB+ vs. ~15 MB `distroless/static`) with an expanded Python/OS CVE surface (`make docker-scan`), slows routine dashboard reads (process-spawn latency on every health/Eco refresh), weakens type safety, and leaves a shell permanently resident in a privileged always-on pod. Using pure-Go SDKs for primary operations and isolated ephemeral `0`-idle Jobs strictly for targeted `az` recipes gets the best of both worlds. |
| **5. Expose `/admin/system/*` on Public Azure Front Door Protected Only by Login Wall** | Route Technical System Administration over the public internet through `frontend-gateway` alongside `/sheets/*` and `/science/*`. | **Rejected.** Unnecessarily exposes infrastructure-control endpoints to internet-wide credential stuffing, zero-day HTTP parser attacks, and DDoS amplification. Placing `frontend-sysadmin` strictly behind Private Internal Ingress in `snet-sysadmin` (plus login wall + MFA) delivers true network + identity defense in depth. |

---

## Rationale & Alignment with PrincessPink Requirements

1. **Direct Fulfillment of Technical System Administration Requirements (`#13`):**
   - *No Azure Console for routine ops:* Predefined actions cover AKS workloads, logs, Eco Modus, PostgreSQL 19+ backups & non-destructive PITR clones, SQLite/Blob compliance, NATS JetStream, Key Vault/PQ TLS/`ML-DSA-65` JWT & KEK/DEK rotation, Stage 8 verification, World Chat draining, and maintenance mode.
   - *Own Azure credentials & selective Azure CLI:* Uses dedicated RG-scoped `id-princesspink-sysadmin-<env>` credentials (never shared game credentials or Subscription Owner) and supports targeted `az` CLI recipes safely inside zero-shell ephemeral Jobs while keeping core services 100% pure Go.
   - *Predefined & frequent actions:* Closed `ActionRegistry` with risk tiers, typed inputs, concurrency locks, and one-click frequent actions eliminates manual command assembly.
   - *Dedicated UI/UX:* Purpose-built pure-Go `frontend-sysadmin` command-center design with environment safety banner, live HTMX execution tracking, confirmation/MFA step-up modals, and unified links to `/admin/website/*` and `/admin/users/*`.
   - *Private & `SYSTEM_ADMIN`-only after login:* Invisible on public Azure Front Door (`404`), isolated in private `snet-sysadmin` behind VPN/ExpressRoute/Bastion, and protected by login wall + `SYSTEM_ADMIN` RBAC + mandatory cloud MFA + fresh MFA step-up.
2. **Harmonized with Every Accepted ADR (`ADR-0001`–`ADR-0024`):**
   - Upholds PostgreSQL 19+ `uuidv7()` & least-privilege schemas (`ADR-0001`, `sysadmin.*`), `libs/logging` PII/secret redaction (`ADR-0003`), low-cardinality `libs/telemetry` metrics (`ADR-0004`), `buf`-linted `libs/proto/princesspink/sysadmin/v1` (`ADR-0005`), `libs/config` fail-fast validation (`ADR-0006`), `libs/uuid` correlation IDs (`ADR-0007`), `SYSTEM_ADMIN` exclusivity & MFA governance (`ADR-0010`), pure-Go application code (`ADR-0011`), 1:1 private-subnet isolation & end-to-end PQ Hybrid TLS 1.3/mTLS (`ADR-0012`, `ADR-0024`), strict 6-page public allow-list (`ADR-0013`), Stage 8 `setup-verify` & break-glass MFA recovery (`ADR-0017`), Eco Modus operational control (`ADR-0018`), and quantum-safe column encryption (`ADR-0024`).

---

## Consequences

### Positive
- **Safe, Portal-Free Day-to-Day Operations:** System Administrators handle routine AKS, PostgreSQL, NATS, Key Vault, World Chat, and Eco Modus operations from one cohesive, audited PrincessPink UI without touching `portal.azure.com`.
- **Dramatically Reduced Blast Radius:** Closed predefined actions, RG-scoped custom Azure RBAC, zero `pods/exec`, zero Key Vault secret-value read, zero Egg-Reserve Blob data read, and zero gameplay/PII schema grants prevent both operator mistakes and lateral-movement escalation.
- **Defense-in-Depth Network & Identity Privacy:** Separating `snet-sysadmin` completely from public `snet-ingress`/`snet-frontend` combines private network reachability with mandatory `SYSTEM_ADMIN` login, cloud MFA, and fresh MFA step-up.
- **Zero Persistent CLI Bloat:** Serving pods remain tiny `CGO_ENABLED=0` `distroless/static` Go images while targeted Azure CLI operations execute in zero-idle ephemeral Jobs with strict Trivy image scanning.

### Trade-offs & Operational Notes
- **Additional Private Subnet & Two Go Services (`snet-sysadmin`):** Adds a 14th isolated VNet subnet (`snet-sysadmin` / namespace `sysadmin` with a small dedicated AKS node pool or private control pool) plus `services/frontend-sysadmin/`, `services/sysadmin-service/`, and `libs/proto/princesspink/sysadmin/v1`.
- **Private Operator Connectivity Prerequisite:** Accessing `/admin/system/*` in cloud `dev`/`staging`/`prod` requires an active Azure VPN Gateway (Entra P2S VPN), ExpressRoute, or Azure Bastion session—an intentional privacy trade-off eliminating public internet exposure.
- **Catalog Maintenance Discipline:** Adding a new infrastructure operation requires explicitly defining a typed, validated, audited entry in `ActionRegistry` (and `libs/proto/princesspink/sysadmin/v1`) through code review rather than running ad-hoc commands—preserving safety and reproducibility at the cost of a deliberate PR step for novel edge-case procedures (true one-off cloud IaC changes remain governed by GitOps Terraform/Bicep PRs).
- **Trivy Patching of Ephemeral `sysadmin-azcli-runner` Image:** Because the ephemeral `sysadmin-azcli-runner` image bundles the upstream Microsoft `az` CLI binary, weekly `security.yml` Trivy scans ([ADR-0009](ADR-0009-github-actions-ci-cd.md)) must pin and refresh its base image promptly alongside Go modules whenever upstream OS/CLI CVEs are published.
- **No Bypass of IaC Drift Governance:** Actions that mutate cloud configuration (such as temporary `AKS_NODEPOOL_SCALE_OVERRIDE` or `EDGE_MAINTENANCE_MODE_TOGGLE`) are explicitly bounded by IaC limits and surfaced with drift/expiry indicators in `/admin/system` so temporary operational overrides are reconciled cleanly with Terraform/Bicep.
