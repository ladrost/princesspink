# PrincessPink — Phase 5 Preparation Checklist (Azure & GitHub, Beginner-Friendly)

- **Target Milestone:** [`Phase4.5 - Azure & GitHub Pre-Flight Preparation`](ROADMAP.md#phase-45-extraordinary-phase--azure--github-pre-flight-preparation) *(Extraordinary Phase executed strictly after Phase 4 and before **Phase 5 — Production Hardening on Azure AKS**)*
- **Audience:** Maintainers and operators who know Git/GitHub basics and local Linux development, **assuming zero prior familiarity with Microsoft Azure or OIDC**
- **Last Updated:** 2027-01-01
- **Authoritative References:** [`docs/ROADMAP.md`](ROADMAP.md), [`docs/SETUP.md`](SETUP.md), [`docs/Concept.md`](Concept.md), [`docs/domain/data-models.md`](domain/data-models.md), [`docs/DEVELOPER_GUIDE.md`](DEVELOPER_GUIDE.md), [`ADR-0001`](architecture/ADR-0001-minimum-postgresql-version.md), [`ADR-0009`](architecture/ADR-0009-github-actions-ci-cd.md), [`ADR-0012`](architecture/ADR-0012-private-subnet-isolation-and-encrypted-cloud-communication.md), [`ADR-0013`](architecture/ADR-0013-static-website-service-and-public-results-presentation.md), [`ADR-0016`](architecture/ADR-0016-technical-system-administration.md), [`ADR-0017`](architecture/ADR-0017-system-setup-and-bootstrap-process.md), [`ADR-0018`](architecture/ADR-0018-eco-modus-on-demand-microservice-activation.md), [`ADR-0023`](architecture/ADR-0023-linux-binaries-only-for-dev-test-and-prod.md), [`ADR-0024`](architecture/ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md), [`ADR-0025`](architecture/ADR-0025-eu-gdpr-compliance-and-user-data-subject-rights.md), [`ADR-0026`](architecture/ADR-0026-ingame-currency-love-pound-pricing-child-support-and-economy.md)

---

## Table of Contents

- [1. How to Use This Guide](#1-how-to-use-this-guide)
- [2. 5-Minute Plain-English Crash Course (Azure & OIDC)](#2-5-minute-plain-english-crash-course-azure--oidc)
  - [2.1 Azure Concepts Translated into Everyday Terms](#21-azure-concepts-translated-into-everyday-terms)
  - [2.2 What OIDC Is (And Why There Is No Azure Password in GitHub)](#22-what-oidc-is-and-why-there-is-no-azure-password-in-github)
  - [2.3 Two Critical Traps That Catch Beginners](#23-two-critical-traps-that-catch-beginners)
- [3. Cost & Billing Warnings (Read Before Clicking Create)](#3-cost--billing-warnings-read-before-clicking-create)
- [4. Phase 4 Readiness Gate (Confirm Everything Local Is Done)](#4-phase-4-readiness-gate-confirm-everything-local-is-done)
- [5. The "Shopping List" — Decisions, Accounts & External Items](#5-the-shopping-list--decisions-accounts--external-items)
  - [5.1 Operator Workstation (Linux Only — ADR-0023)](#51-operator-workstation-linux-only--adr-0023)
  - [5.2 Public Domain, DNS & WebAuthn Identity](#52-public-domain-dns--webauthn-identity)
  - [5.3 EU/EEA Transactional Email (SMTP) Provider](#53-eueea-transactional-email-smtp-provider)
  - [5.4 Legal Disclosures, GDPR & Human Roles](#54-legal-disclosures-gdpr--human-roles)
  - [5.5 Third-Party CI Token & Maintainer Signing Key](#55-third-party-ci-token--maintainer-signing-key)
- [6. Microsoft Azure Preparation (Step-by-Step)](#6-microsoft-azure-preparation-step-by-step)
  - [6.1 Create Subscription, Find Your Three Core UUIDs & Set Billing Alerts](#61-create-subscription-find-your-three-core-uuids--set-billing-alerts)
  - [6.2 Target Azure Region: Sweden Central (`swedencentral`) & PostgreSQL 19+ Availability](#62-target-azure-region-sweden-central-swedencentral--postgresql-19-availability)
  - [6.3 Azure Database for PostgreSQL 19+ Flexible Server Instance Sizing & Benchmarks](#63-azure-database-for-postgresql-19-flexible-server-instance-sizing--benchmarks)
  - [6.4 Register Azure Resource Providers](#64-register-azure-resource-providers)
  - [6.5 Check & Request VM vCPU Quotas Early](#65-check--request-vm-vcpu-quotas-early)
  - [6.6 Plan Resource Groups & Terraform Remote State Storage](#66-plan-resource-groups--terraform-remote-state-storage)
  - [6.7 Plan Your VNet CIDR Map (All 14 Subnets + Optional Access Subnets)](#67-plan-your-vnet-cidr-map-all-14-subnets--optional-access-subnets)
  - [6.8 Choose How You Will Reach Private AKS & SysAdmin (`snet-sysadmin`)](#68-choose-how-you-will-reach-private-aks--sysadmin-snet-sysadmin)
  - [6.9 Provision Private Azure Container Registry (ACR) — *Early Phase 5 First Gate*](#69-provision-private-azure-container-registry-acr--early-phase-5-first-gate)
  - [6.10 Create the GitHub Actions OIDC Identity & Trust Rule (Keyless Auth)](#610-create-the-github-actions-oidc-identity--trust-rule-keyless-auth)
  - [6.11 Plan the Dedicated Runtime SysAdmin Identity (`id-princesspink-sysadmin-<env>`)](#611-plan-the-dedicated-runtime-sysadmin-identity-id-princesspink-sysadmin-env)
  - [6.12 Prepare Your Azure Key Vault Premium Secrets, CMKs & KEK Inventory](#612-prepare-your-azure-key-vault-premium-secrets-cmks--kek-inventory)
  - [6.13 Edge Checklist for Azure Front Door (`>= 16 KiB` Buffers & Pre-Launch Hold)](#613-edge-checklist-for-azure-front-door--16-kib-buffers--pre-launch-hold)
- [7. GitHub Preparation (Step-by-Step)](#7-github-preparation-step-by-step)
  - [7.1 Add Repository Secrets](#71-add-repository-secrets)
  - [7.2 Add Repository Variables](#72-add-repository-variables)
  - [7.3 Create GitHub Environments & Approval Gates](#73-create-github-environments--approval-gates)
  - [7.4 Verify GitHub Actions Permissions](#74-verify-github-actions-permissions)
  - [7.5 Enable GitHub Code Security & Vulnerability Features](#75-enable-github-code-security--vulnerability-features)
  - [7.6 Configure Branch & Tag Protection Rulesets (Mandatory for Go Modules)](#76-configure-branch--tag-protection-rulesets-mandatory-for-go-modules)
  - [7.7 Milestone & Phase 4.5 / Phase 5 Backlog Check](#77-milestone--phase-45--phase-5-backlog-check)
- [8. Master Printable To-Do Checklist](#8-master-printable-to-do-checklist)
- [9. Smoke-Test Dry-Run (Verify GitHub ↔ Azure OIDC + ACR Before AKS)](#9-smoke-test-dry-run-verify-github--azure-oidc--acr-before-aks)
- [10. Common Pitfalls & Troubleshooting Cheat Sheet](#10-common-pitfalls--troubleshooting-cheat-sheet)

---

## 1. How to Use This Guide

Up through **Phase 4**, PrincessPink runs **100% locally on Linux** (Docker Compose, Testcontainers, and local quality gates) and on free `ubuntu-latest` GitHub Actions runners. Neither an Azure account nor Azure Container Registry (ACR) nor Azure Kubernetes Service (AKS) is required during Phases 0–4 ([`docs/ROADMAP.md` §2.1](ROADMAP.md#21-azure-acr--azure-aks-access-requirements-across-phases-05)).

The moment **Phase 4** finishes and you prepare to cross into **Phase 5 (Production Hardening on Azure AKS)**, you enter real cloud infrastructure. Per [`docs/ROADMAP.md` §5](ROADMAP.md#phase-45-extraordinary-phase--azure--github-pre-flight-preparation), all preparation items in this guide are handled inside an **extraordinary pre-flight phase (`Phase 4.5 — Azure & GitHub Pre-Flight Preparation`)** inserted strictly between Phase 4 and Phase 5:

1. **First (at Phase 4 completion):** Review and update this checklist (`docs/PHASE5_AZURE_GITHUB_CHECKLIST.md`) to confirm every Azure (`swedencentral` availability & PostgreSQL 19+ Flexible Server SKUs), Entra ID/OIDC, **Azure Key Vault Premium** secret/CMK/KEK inventory, Go version, NATS/PostgreSQL 19+, GitHub Actions, and cost detail is still up to date after Phases 2–4.
2. **Second:** Produce concrete, dependency-ordered Kanban/Scrum tasks (`P4.5-01`–`P4.5-NN`, matching the exact [Phase 1](ROADMAP.md#6-phase-1--platform-foundation-kanban--scrum-task-board) and [Phase 2](ROADMAP.md#7-phase-2--character-sheet-chat-static-website--frontend-mvp-kanban--scrum-task-board) board format) inside `docs/ROADMAP.md` + synced GitHub Issues covering every todo here in strict accomplishment order.
3. **Third (during Extraordinary Phase 4.5):** Accomplish every task (`Waves 4.5A`–`4.5E`) and pass the [§9 Smoke-Test Dry-Run](#9-smoke-test-dry-run-verify-github--azure-oidc--acr-before-aks) **before** Phase 5 IaC/AKS begins.

> **Order Matters:** Complete [§3 Cost Warnings](#3-cost--billing-warnings-read-before-clicking-create), [§5 Shopping List](#5-the-shopping-list--decisions-accounts--external-items), [§6.1–6.8 Azure Account, Region (`swedencentral`), PostgreSQL Sizing, Quotas & Network Planning](#6-microsoft-azure-preparation-step-by-step), [§6.9–6.10 Shared Private ACR & OIDC](#69-provision-private-azure-container-registry-acr--early-phase-5-first-gate), and [§7 GitHub Preparation](#7-github-preparation-step-by-step) in the exact wave order (`4.5A` → `4.5E`) documented in [`docs/ROADMAP.md`](ROADMAP.md#phase-45-extraordinary-phase--azure--github-pre-flight-preparation) **before** writing or running Phase 5 Terraform/Bicep scripts.

---

## 2. 5-Minute Plain-English Crash Course (Azure & OIDC)

If you have never used Microsoft Azure or OIDC before, read this section once—everything else in this document will click into place immediately.

### 2.1 Azure Concepts Translated into Everyday Terms

| Azure Term | Plain-English Meaning | What PrincessPink Uses It For |
| :--- | :--- | :--- |
| **Microsoft Entra ID (Tenant)** | The "ID badge office" for your organization/account. Has a UUID called **`AZURE_TENANT_ID`**. | Stores user logins, robot accounts (Managed Identities), and OIDC trust rules with GitHub. *(Note: End-user Players/Scientists do **not** use Entra ID—they register inside `user-admin`.)* |
| **Azure Subscription** | Your "billing contract / credit card wrapper." Has a UUID called **`AZURE_SUBSCRIPTION_ID`**. | Everything you create in Azure bills to a Subscription and has vCPU quotas per region. |
| **Resource Group (`rg-...`)** | A labeled folder inside a Subscription (e.g., `rg-princesspink-dev`, `rg-princesspink-prod`). | Keeps `dev`, `staging`, and `prod` cleanly separated. Permissions can be locked strictly to one folder. |
| **User-Assigned Managed Identity** | A **passwordless robot account** inside Azure. Has a UUID called **`Client ID`** (`AZURE_CLIENT_ID`). | Two distinct uses in PrincessPink: (1) letting GitHub Actions push containers to ACR / deploy to AKS, and (2) letting `sysadmin-service` manage only `rg-princesspink-<env>` ([`ADR-0016`](architecture/ADR-0016-technical-system-administration.md)). |
| **Virtual Network (VNet) & Subnets (`snet-*`)** | A private fenced office building (`VNet`) divided into 14 locked rooms (`subnets`). | Every Kubernetes namespace gets its own locked private subnet with zero public IP addresses ([`ADR-0012`](architecture/ADR-0012-private-subnet-isolation-and-encrypted-cloud-communication.md)). |
| **Private Endpoint** | A private underground cable connecting your VNet directly to an Azure cloud service. | Connects AKS pods privately to ACR, PostgreSQL, Key Vault, Blob Storage, and Azure Monitor so traffic never touches the public internet. |
| **Azure Container Registry (ACR)** | Your private Docker image warehouse (`<name>.azurecr.io`). | Stores multi-architecture Linux images (`linux/amd64` + `linux/arm64`) for all Phase 1–5 microservices. |
| **Azure Kubernetes Service (AKS)** | Managed cluster of Linux virtual machines running your Docker containers. | Runs all 40+ PrincessPink pods, scaled up/down automatically by KEDA (**Eco Modus**, [`ADR-0018`](architecture/ADR-0018-eco-modus-on-demand-microservice-activation.md)). |
| **Azure Key Vault Premium** | Bank vault with **FIPS 140-3 Level 3 HSM-backed keys** (`RSA-HSM`/`EC-HSM`), secrets, and TLS certificates inside one vault per environment. | Stores HSM-backed Customer-Managed Keys (CMKs) for Double Encryption at Rest and mounts secrets/KEKs directly into pod memory via the Secrets Store CSI Driver (`*_FILE`, [`ADR-0006`](architecture/ADR-0006-shared-configuration-library.md), [`ADR-0024`](architecture/ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md)). |
| **Azure Front Door** | Microsoft's global public front desk (reverse proxy / WAF / CDN / TLS edge). | The **only** public entrance for browser users; forwards to `snet-ingress`, enforces `>= 16 KiB` header buffers, and returns `404` on `/admin/system*`. |
| **Azure Bastion / VPN Gateway** | Private staff side-door into the fenced building (`VNet`). | Lets **you** (the operator) reach the Private AKS API and private `snet-sysadmin` console without exposing them to the public internet. |

### 2.2 What OIDC Is (And Why There Is No Azure Password in GitHub)

**The old way (forbidden here):** You created a static password ("Client Secret") in Azure and pasted it into GitHub Secrets. If that password leaked, anyone could push malicious images; if it expired, CI suddenly broke.

**The OIDC way ("Workload Identity Federation"):**

1. You create a passwordless robot identity in Azure (for example, `id-princesspink-github-acr`).
2. Inside Azure, you attach a **Federated Identity Credential**—essentially writing down: *"I trust cryptographically signed ID badges issued by `https://token.actions.githubusercontent.com` **only if** the badge proves it came from repository `ladrost/princesspink`."*
3. When `.github/workflows/release-service.yml` runs on GitHub, GitHub hands Azure that short-lived badge (`id-token: write`).
4. Azure checks the signature and the exact claim rules, and gives the workflow a **temporary ~1-hour token** to push Docker images to ACR.
5. **No Azure passwords or private keys ever live inside GitHub.** Notice that `AZURE_CLIENT_ID`, `AZURE_TENANT_ID`, and `AZURE_SUBSCRIPTION_ID` are just UUID identifiers (like a username and bank routing number)—they are useless without the signed GitHub OIDC token!

### 2.3 Two Critical Traps That Catch Beginners

Read these two warnings carefully—they are the #1 and #2 reasons first-time Azure + GitHub OIDC setups fail:

1. **Trap #1 — Standard Azure Federated Credentials Do NOT Support Wildcards on Git Tags:**
   - When `.github/workflows/release-service.yml` runs on a service release tag push (such as `user-admin/v0.2.0` or `website-service/v0.1.0`), GitHub sets the default OIDC `subject` (`sub`) claim to `repo:ladrost/princesspink:ref:refs/tags/user-admin/v0.2.0`—which changes for every service and every version!
   - Standard Entra ID Federated Credentials require an **exact string match** (wildcards like `refs/tags/*` are rejected unless you use a newer Flexible Federated Credential).
   - **Clean Solutions (pick one in [§6.10](#610-create-the-github-actions-oidc-identity--trust-rule-keyless-auth)):**
     - **Option A (Recommended):** Add a GitHub Environment (e.g., `environment: acr-publish`) to the `publish` job in `.github/workflows/release-service.yml` early in Phase 5. Then GitHub sends a single fixed exact subject `repo:ladrost/princesspink:environment:acr-publish` for *every* tag across all 40+ microservices—plus you can attach approval gates if desired.
     - **Option B:** Use **Entra ID Flexible Federated Identity Credentials** (`claims['sub'] matches 'repo:ladrost/princesspink:ref:refs/tags/*' and claims['repository_id'] eq '<numeric-repo-id>'`).
2. **Trap #2 — Private ACR (`publicNetworkAccess: Disabled`) Blocks GitHub-Hosted `ubuntu-latest` Runners:**
   - Standard GitHub Actions runners (`runs-on: ubuntu-latest`) live on GitHub's public cloud servers, **not** inside your private Azure VNet.
   - If you completely disable public network access on your Private ACR (allowing only the `snet-private-endpoints` Private Endpoint), `release-service.yml` and `security.yml` (`trivy-acr`) will time out when trying to log in or push to `<acr>.azurecr.io`!
   - As noted in [`docs/ROADMAP.md` §2.1](ROADMAP.md#21-azure-acr--azure-aks-access-requirements-across-phases-05), once you disable public access on ACR and Private AKS, deployment and publishing jobs must run either on a **VNet-integrated GitHub Actions runner** (GitHub Team/Enterprise Azure VNet integration, or an ephemeral self-hosted Linux runner VM/pod inside a dedicated runner subnet in your VNet) — OR during initial `dev` bring-up, temporarily restrict ACR network rules carefully until your VNet-integrated runner is active.

---

## 3. Cost & Billing Warnings (Read Before Clicking Create)

Cloud bills can surprise beginners quickly—especially with enterprise security features. **Set billing alerts first ([§6.1](#61-create-subscription-find-your-three-core-uuids--set-billing-alerts))** and understand which components cost real money 24/7 even when nobody is playing:

| Component | Typical Rough Monthly Cost Ballpark | Billing Trap / Important Note |
| :--- | :--- | :--- |
| **Azure Key Vault Premium** *(Selected over Managed HSM — `ADR-0024`)* | **~$15–$50 USD/month** per environment *(~$1–$5/HSM-key/mo + ~$0.03–$0.15 per 10k ops)* | **ARCHITECTURAL DECISION:** PrincessPink standardizes on **Azure Key Vault Premium** across `dev`, `staging`, and `prod` instead of single-tenant **Azure Key Vault Managed HSM** (~$2,300–$2,400+/mo continuous, ~$3.20/hr unpausable, still billed during 7–90 day soft-delete!). Key Vault Premium provides **FIPS 140-3 Level 3 HSM-backed keys** (`RSA-HSM`) for all CMK Double Encryption (PostgreSQL 19+, AKS disks, ACR, Blob Storage) plus CSI-mounted secrets (`*_FILE`) and certificates in one vault—saving **>$27,000/yr per environment** without weakening [`ADR-0024`](architecture/ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md)'s four-layer quantum-safe defense (`hpke.MLKEM1024P384()`, `ppenc1` AEAD, `ML-DSA-65`, PQ Hybrid TLS 1.3). **Portal trap:** When creating the vault, pick **Key Vault → Pricing tier: Premium** — do **not** create a "Key Vault Managed HSM" resource by mistake! |
| **Azure Front Door** | Standard ~$35+/mo vs. **Premium ~$330+/mo** | Private Link origins directly to an internal load balancer require Azure Front Door **Premium**. |
| **Private Connectivity (`Bastion` / `VPN Gateway`)** | Bastion Developer: low/free in supported regions; Bastion Standard / VPN Gateway: **~$140+/mo** each | Needed to reach Private AKS and `snet-sysadmin` (`ADR-0016`). Prefer **Azure Bastion Developer** (or spinning up a small on-demand jumpbox) in `dev` to save money. |
| **Azure Container Registry (ACR)** | **Premium SKU ~$16–$50/mo** (+ storage) | **Premium** is required for Private Endpoints and Customer-Managed Keys (CMK). |
| **Azure PostgreSQL 19+ Flexible Server** *(see [§6.3](#63-azure-database-for-postgresql-19-flexible-server-instance-sizing--benchmarks))* | `dev` `Standard_B2ms` (stopped off-hours): **~$15–$55/mo**; `staging` `Standard_D2ds_v5`: **~$130–$170/mo**; `prod` `Standard_D4ds_v5` + Zone HA + Premium SSD v2: **~$520–$650/mo** *(~$270–$330/mo single-AZ)* | Right-sized in [§6.3](#63-azure-database-for-postgresql-19-flexible-server-instance-sizing--benchmarks) for 9 schemas (122 tables), 16 DB-querying microservices, Built-in PgBouncer, and `ppenc1` AEAD WAL load in `swedencentral`. Can be stopped manually in `dev` when idle. |
| **AKS Node Pools (`Eco Modus`, `ADR-0018`)** | Tier 0 Core always-on (~2–4 small VMs); Tiers 1–4B **~$0 idle** in `DEEP_ECO` | AKS control plane standard tier is ~$73/mo (Free tier exists for non-SLA `dev`, though lacks uptime SLA). **Eco Modus `DEEP_ECO`** (`minCount = 0` + Ephemeral OS Disks) cuts idle worker VM costs by ~65–80% while keeping Tier 0 always on. |
| **NAT Gateway / Private Endpoints / Log Analytics** | ~$32/mo per NAT Gateway + ~$7.50/mo per Private Endpoint + ingestion GBs | Every Private Endpoint (`ACR`, `Key Vault Premium`, `Blob`, `AMPLS`) has a small hourly fee plus data processed. |

> **Golden Rule for `dev` vs. `prod`:** Start with **one `dev` environment** in **`swedencentral`** first using **Azure Key Vault Premium**, `DEEP_ECO`, and a stoppable `Standard_B2ms` PostgreSQL Flexible Server; verify every workflow and script cleanly before provisioning `prod` Zone-Redundant HA clusters (`Standard_D4ds_v5` PostgreSQL + always-on Tier 0 AKS) once your billing alerts are active.

---

## 4. Phase 4 Readiness Gate (Confirm Everything Local Is Done)

Assuming Phase 4 is finished, verify these local & CI items are green on `main` **before** investing time or money in Phase 5 cloud setup:

- [ ] All Phase 1–4 milestones (`Phase1`, `Phase2`, `Phase3`, `Phase4`) are complete and signed off in [`docs/ROADMAP.md`](ROADMAP.md), this checklist has been reviewed and updated for post-Phase-4 currency, and the ordered **Extraordinary Phase 4.5 Kanban/Scrum Task Board (`P4.5-*`)** is authored in [`docs/ROADMAP.md`](ROADMAP.md#phase-45-extraordinary-phase--azure--github-pre-flight-preparation).
- [ ] All shared libraries (`libs/*`) and all Phase 1–4 microservices (`services/*` — `frontend-*`, `website-service`, `user-admin`, `chat-*`, `character-registry`, `economy-service`, `sheet-aggregator`, `portrait-renderer`, 54 `attr-*` [incl. `attr-wallet-balance`], `gamification-service`, 18 `sim-*`, 7 `stats-*`) carry valid `VERSION`, `README.md`, `CHANGELOG.md`, `LICENSE`, and static Linux `Dockerfile`s (`distroless/static`, `CGO_ENABLED=0`).
- [ ] Full Linux quality gate passes cleanly on `main` with `GOWORK=off`:
  - `make versions` (zero internal `libs/*` commit pseudo-versions or `replace` directives)
  - `GOWORK=off make check` (including `70.0%–90.0%` coverage on every `services/*` module)
  - `GOWORK=off make doc`
  - `make qodana` (`0` problems, BSD-3-Clause license audit green)
  - `make proto-lint && make proto-breaking && make proto-gen-check`
  - `make refdata-verify` (all read-only scientific SQLite datasets pass `SHA-384` + `ML-DSA-65` signature verification)
  - `GOWORK=off make test-sim` and `GOWORK=off make test-integration`
  - `make docker-build && make docker-scan` (`0` `HIGH`/`CRITICAL` CVEs)
- [ ] Local Linux Compose end-to-end verification (`make dev-up && make setup-local && make setup-verify`) passes cleanly across all Phase 1–4 profiles.

---

## 5. The "Shopping List" — Decisions, Accounts & External Items

Gather or decide every item below **outside** of Azure and GitHub first.

### 5.1 Operator Workstation (Linux Only — ADR-0023)

PrincessPink enforces a strict **Linux-binaries-only** policy across Dev, Test, and Prod ([`ADR-0023`](architecture/ADR-0023-linux-binaries-only-for-dev-test-and-prod.md)).

- [ ] **Linux execution environment** ready (`linux/amd64` or `linux/arm64`: native Linux, Linux VM, Linux Dev Container, or Windows WSL2 running Linux).
- [ ] **Required operator CLI tools installed inside Linux:**
  - `git` & GNU `make` & `bash`
  - `go` (`1.27.5+`, or current pinned `GO_VERSION` per [`docs/GO_UPGRADE_CHECKLIST.md`](GO_UPGRADE_CHECKLIST.md))
  - `docker` (with `docker buildx` & Docker Compose)
  - **Azure CLI (`az`)** (latest Linux package from Microsoft)
  - **IaC CLI:** **Terraform** (`terraform`) and/or **Bicep** (`az bicep install`)
  - **Kubernetes CLIs:** **`kubectl`** and **`helm`**
  - *(Optional local preview/checks)* `trivy`, `qodana` (`make tools-qodana`), `psql` client (v19+)

### 5.2 Public Domain, DNS & WebAuthn Identity

- [ ] **Purchase/own a domain name** (e.g., `princesspink.example` or `yourdomain.org`) at a reputable DNS registrar (or Azure DNS).
- [ ] **Plan exact hostnames per environment:**
  - Public browser URL: e.g., `https://dev.princesspink.example`, `https://staging.princesspink.example`, `https://princesspink.example`
  - Private technical sysadmin URL (resolvable **only** inside private VNet/VPN/Bastion, **never** public DNS): e.g., `https://admin.internal.princesspink.prod` ([`ADR-0016`](architecture/ADR-0016-technical-system-administration.md))
- [ ] **Record exact values needed by `libs/config` & `user-admin` (`services/user-admin/internal/config/config.go`):**
  - `AUTH_WEBAUTHN_RP_ID` (e.g., `princesspink.example` — must match the public domain!)
  - `AUTH_WEBAUTHN_ALLOWED_ORIGINS` (exact `https://...` origins, no wildcards)
  - `WS_ALLOWED_ORIGINS` (exact `https://...` origins for `frontend-chat` `wss://` anti-CSWSH checks, [`ADR-0022`](architecture/ADR-0022-websocket-website-ui-counterparts-and-internal-data-transfer.md))
  - `AUTH_TOTP_ISSUER` & `AUTH_WEBAUTHN_RP_NAME` (e.g., `PrincessPink`)
- [ ] **Public TLS Certificate Plan:** Azure Front Door Managed Certificates (automatic free TLS for custom domains pointing to Front Door) or uploaded EV/OV/ACME certificate.
- [ ] **Email DNS Records Ready:** Access to edit `TXT` (`SPF`, `DKIM`, `DMARC`) and `CNAME` records on your domain for email verification delivery.

### 5.3 EU/EEA Transactional Email (SMTP) Provider

In `staging` and `prod`, `REQUIRE_EMAIL_VERIFICATION=true` is mandatory ([`ADR-0010`](architecture/ADR-0010-user-admin-auth-rbac-and-group-management.md)), and password resets + GDPR Art. 16 email changes (`ConfirmEmailChange`) send real transactional emails.

- [ ] **Pick an EU/EEA-resident transactional email / SMTP provider** (or one offering EU Standard Contractual Clauses [SCCs] per [`ADR-0025`](architecture/ADR-0025-eu-gdpr-compliance-and-user-data-subject-rights.md)):
  - Examples: **Azure Communication Services Email** (configured in EU geography), **Postmark (EU)**, **Brevo / Mailjet (EU)**, or a self-hosted EU MTA.
- [ ] **Verify sender domain** (`noreply@princesspink.example`) with `SPF`, `DKIM`, and `DMARC`.
- [ ] **Save SMTP details safely** (not in Git!): `SMTP_HOST`, `SMTP_PORT` (TLS 1.3 / STARTTLS `587` or `465`), `SMTP_USER`, and `SMTP_PASSWORD` (to be stored in Azure Key Vault as `SMTP_PASSWORD_FILE`).
- [ ] **Document the SMTP provider name & country** so you can list it as a sub-processor in your `/privacy` page!

### 5.4 Legal Disclosures, GDPR & Human Roles

Remember [`docs/SETUP.md`](SETUP.md) Stage 7 & 8: **Stage 8 `setup-verify` blocks public `staging`/`prod` launch** if `/imprint` and `/privacy` still contain placeholder text!

- [ ] **Prepare Imprint (`/imprint`) copy:** Legal operator / entity name, physical postal address, contact email, registration/VAT details if applicable under local law (e.g., German DDG §5 / EU rules).
- [ ] **Prepare Privacy Policy (`/privacy`) copy ([`ADR-0025`](architecture/ADR-0025-eu-gdpr-compliance-and-user-data-subject-rights.md)):**
  - Data Controller identity + Data Protection Officer (DPO) or privacy contact email
  - EU/EEA Azure region disclosure (**`swedencentral` — Sweden Central**, with EU paired backup region `swedensouth`; or fallback EU/EEA region `germanywestcentral` / `westeurope` if needed) & SMTP sub-processor disclosure
  - Strictly-necessary security cookies list (`HttpOnly; Secure; SameSite=Strict` refresh/CSRF cookies—zero ad/analytics trackers)
  - Lawful bases (Art. 6) and retention schedule (`GDPR_SESSION_RETENTION_DAYS=30`, `GDPR_EXPORT_TTL=72h`, `GDPR_ERASURE_GRACE_PERIOD=168h`, `GDPR_AUDIT_RETENTION_DAYS=730`, `GDPR_BAN_HOLD_RETENTION_DAYS=365`)
  - Art. 15–21 rights instructions (`/account/privacy*`) and competent EU Supervisory Authority complaint notice
- [ ] **Designate the Initial Exclusive `SYSTEM_ADMIN` Person & Account Email:**
  - `SYSTEM_ADMIN` enforces **hard single-role exclusivity** ([`ADR-0010`](architecture/ADR-0010-user-admin-auth-rbac-and-group-management.md)): this account **cannot** own characters, join Groups, play RPG sheets, chat, or view `/science/*`! If the admin also wants to play or research, they must register a separate personal `PLAYER` or `SCIENTIST` account.
  - Have a **TOTP authenticator app** (1Password, Bitwarden, Aegis, etc.) and/or **WebAuthn Passkey / YubiKey** ready for mandatory first-login MFA enrollment.
  - Have an **offline break-glass storage place** (encrypted password manager vault or physical safe) for `SYSTEM_ADMIN`'s single-use `mfa_recovery_codes`, Key Vault Premium CMK backups (`az keyvault key backup`), and offline encrypted escrow backups of the 9+1 application-level `ML-KEM-1024` Root KEKs.
- [ ] **Designate Your First Community `GAME_MASTER` Volunteer:**
  - At system start (`active_gm_count == 0`), a trusted person registers publicly at `/auth/sign-up` as `PLAYER`, verifies email + MFA, and the `SYSTEM_ADMIN` promotes them via `NominateInitialGameMaster` ([`docs/SETUP.md`](SETUP.md) Stage 7).

### 5.5 Third-Party CI Token & Maintainer Signing Key

- [ ] **JetBrains Qodana Cloud Project Token (`QODANA_TOKEN`):**
  - Sign into [Qodana Cloud](https://qodana.cloud/) with GitHub, register `ladrost/princesspink` (free for open-source BSD-3-Clause projects), and copy the project token for GitHub Secret `QODANA_TOKEN` and local `.local/secrets/qodana-token` ([`docs/DEVELOPER_GUIDE.md` §9.3](DEVELOPER_GUIDE.md#93-static-analysis-linting--security-gates-golangciyml-qodanayaml)).
- [ ] **Production `ML-DSA-65` Reference Dataset Signing Key (`tools/refdata`, `data/refdata/manifest.json`):**
  - Local dev uses `.local/secrets/refdata-signing-key` (`make refdata-build`), which is strictly for local testing.
  - Before shipping production scientific curves (or approving Phase 4 Research Change Requests), ensure the production **FIPS 204 `ML-DSA-65`** private signing key is generated and stored strictly offline in an encrypted maintainer custody vault (never committed to Git or mounted on serving pods), with only its public SPKI key committed in `data/refdata/manifest.json`!

---

## 6. Microsoft Azure Preparation (Step-by-Step)

### 6.1 Create Subscription, Find Your Three Core UUIDs & Set Billing Alerts

1. **Create a Microsoft Azure Account & Subscription** at [portal.azure.com](https://portal.azure.com) (using a dedicated Microsoft account/Entra ID protected with strong MFA!).
2. **Log in from your Linux terminal** and verify your Tenant and Subscription UUIDs:

   ```bash
   az login
   az account show --output table
   ```

   Record these two UUIDs securely (you will enter them into GitHub Secrets later):
   - **`AZURE_TENANT_ID`** (`tenantId` column)
   - **`AZURE_SUBSCRIPTION_ID`** (`id` column)
3. **Set a Budget & Alert Immediately (Do Not Skip!):**
   - In Azure Portal: search **`Cost Management + Billing`** → **`Budgets`** → **`+ Add`**.
   - Set a realistic monthly cap (for example, `$100` for initial `dev` testing), add alert thresholds at **50%**, **80%**, and **100%**, and enter your email address.

### 6.2 Target Azure Region: Sweden Central (`swedencentral`) & PostgreSQL 19+ Availability

**Architectural Hosting Decision:** PrincessPink will be hosted in Microsoft Azure's **Sweden Central** region (**if possible**), aligning full **EU/EEA GDPR data residency** ([`ADR-0025`](architecture/ADR-0025-eu-gdpr-compliance-and-user-data-subject-rights.md)), **3 Availability Zones (AZs)** for Zone-Redundant High Availability, EU paired geo-backup region **`swedensouth`**, and **100% renewable carbon-free energy** (harmonizing with Eco Modus [`ADR-0018`](architecture/ADR-0018-eco-modus-on-demand-microservice-activation.md)).

> **Azure CLI / IaC Naming Note:** Although often called *"Central Sweden"* (`centralsweden`), Microsoft Azure's exact programmatic `--location` / ARM identifier is **`swedencentral`**. Always pass **`swedencentral`** to `az`, Terraform, and Bicep (passing `centralsweden` returns `LocationNotFound`).

- **Primary Region:** **`swedencentral`** *(Sweden Central — EU/EEA, 3 AZs, paired backup region `swedensouth`)*.
- **Conditional Fallback ("If Possible" Rule):** Before running Phase 5 Terraform/Bicep, verify with the commands below that **`swedencentral`** offers **(1) PostgreSQL 19+ GA** on Azure Database for PostgreSQL Flexible Server ([`ADR-0001`](architecture/ADR-0001-minimum-postgresql-version.md)), **(2) the required Intel Flexible Server SKUs** (`Standard_D4ds_v5` / `Standard_E4ds_v5` + Premium SSD v2; see [§6.3](#63-azure-database-for-postgresql-19-flexible-server-instance-sizing--benchmarks)), and **(3) AKS Ephemeral OS Disk VM capacity** (`Standard DSv5` / `Standard Dpsv5` ARM64). If any mandatory Phase 5 capability is temporarily unavailable or quota-constrained in `swedencentral`, fall back to secondary EU/EEA regions **`germanywestcentral`** (Frankfurt) or **`westeurope`** (Netherlands) until `swedencentral` parity is available.

```bash
REGION="swedencentral"

# 1. Verify PostgreSQL 19+ Flexible Server versions & Intel v5 SKUs in swedencentral
az postgres flexible-server list-skus --location "${REGION}" --output table | head -n 40

# 2. Check AKS Kubernetes versions available in swedencentral
az aks get-versions --location "${REGION}" --output table

# 3. Verify Azure Key Vault Premium availability in swedencentral
az provider show --namespace Microsoft.KeyVault --query "resourceTypes[?resourceType=='vaults'].locations[]" --output tsv | grep -i "Sweden Central"
```

> **Note (`ADR-0001`):** Make sure PostgreSQL 19+ Flexible Server is supported in `swedencentral`, plan to enable **Microsoft Entra ID authentication** (`DB_AUTH_MODE=entra_id` alongside `SCRAM-SHA-256`) and TLS 1.3 (`sslmode=verify-full`), and confirm your configuration uses `io_method = worker` (`io_min_workers`/`io_max_workers`)—never `io_uring` or removed PG 18 `io_workers`.

### 6.3 Azure Database for PostgreSQL 19+ Flexible Server Instance Sizing & Benchmarks

Choosing the right Azure Database for PostgreSQL Flexible Server SKU requires analyzing **what actually queries PostgreSQL** in PrincessPink—not merely counting total microservices!

#### 1. Exact PrincessPink Database Workload Profile (9 Schemas · 122 Tables · 16 Direct-DB Microservices)

Although PrincessPink comprises **90+ independently versioned Go microservices**, strict DDD Bounded-Context isolation ([`docs/domain/data-models.md` §2.2](domain/data-models.md#22-complete-microservice-to-bounded-context-ownership-matrix)) guarantees that **80+ stateless/SQLite services hold ZERO PostgreSQL credentials** (all 7 `frontend-*` + `portrait-renderer`, `sheet-aggregator`, all 54 `attr-*` calculators, 17 non-clock `sim-*` engines, and `eco-orchestrator`).

Exactly **16 stateful microservices** (plus short-lived ephemeral `migrate`, `bootstrap`, and `gdpr-sweep` Jobs) query PostgreSQL directly across **9 isolated schemas (122 tables total, ~255+ B-tree & GiST indexes)** using **12 distinct least-privilege runtime database roles**:

| # | Schema (Tables) | Direct-DB Microservices (Count) | Runtime DB Role(s) | Eco Tier | Query & I/O Workload Profile |
| :-: | :--- | :--- | :--- | :---: | :--- |
| 1 | **`user_admin.*`** *(23)* | `user-admin` *(1)* | `user_admin_app` | Tier 0 | High-frequency short OLTP reads/writes: `email_bidx` login, `AuthorizeAction`, sessions, groups, GDPR crypto-shredding, append-only `audit_logs` + `outbox_events`. |
| 2 | **`website.*`** *(9)* | `website-service` *(1)* | `website_app` | Tier 0 | Very light read-mostly static pages & cached `service_result_snapshots` (in-memory/ETag shielded). |
| 3 | **`chat.*`** *(10)* | `chat-world-registry`, `chat-service` *(2)* | `chat_world_registry_app`, `chat_service_app` | Tier 3 | Append-heavy `chat.messages` (`uuidv7()` cursor reads + per-channel AEAD `body_enc`), read markers, global `user_blocks`. |
| 4 | **`character_registry.*`** *(31)* | `character-registry` *(1)* | `character_registry_app` | Tier 2B | **Primary OLTP CPU/RAM/IOPS driver:** 31 tables (incl. `character_simulated_segments` per `ADR-0027`), append-only `character_attribute_history` ledger, `WITH RECURSIVE ... CYCLE` / SQL-PGQ lineage DAGs, `EXCLUDE USING gist` pregnancy & simulated-segment windows, canonical-UUID `FOR UPDATE` simulation/transfer locks, lazy DP/breast evaluation. |
| 5 | **`economy.*`** *(12)* | `economy-service` *(1)* | `economy_app` | Tier 2B | High-integrity short double-entry OLTP (`wallet_accounts` `FOR UPDATE`, append-only `ledger_transactions` + deferred zero-sum `ledger_postings`, child support & shop inventory). |
| 6 | **`sim_clock.*`** *(5)* | `sim-clock` *(1)* | `sim_clock_app` | Tier 4A | Very light periodic per-Group clock tick & state-transition updates. |
| 7 | **`gamification.*`** *(13)* | `gamification-service` *(1)* | `gamification_app` | Tier 2A | Moderate async NATS consumer writes (`xp_ledger`, milestones, codex, almanacs) + cached progression reads. |
| 8 | **`stats.*`** *(14)* | `stats-ingestor`, `stats-aggregator`, 5 `stats-*` calculators *(7)* | `stats_ingestor_app`, `stats_aggregator_app`, `stats_reader_app` | Tier 1 | **Primary OLAP/scan burst driver:** async fact ingestion + analytical biostatistics (`Kaplan-Meier`, `HWE`, `LMS` quantiles, `GROUP BY` scans); heavily shielded by `stats.computed_snapshots` cache and sleeps at `0` replicas when no `SCIENTIST` is online. |
| 9 | **`sysadmin.*`** *(5)* | `sysadmin-service` *(1)* | `sysadmin_app` | Always-On (`prod`) | Negligible query volume (`action_executions` + `action_locks` strictly on operator actions). |

#### 2. Connection-Pool Math & Why Built-In PgBouncer Is Mandatory

Per [`libs/config/transport.go`](../libs/config/transport.go), every stateful service defaults to **`DB_POOL_MIN_CONNS=0`** and **`DB_POOL_MAX_CONNS=10`** (`MaxConnIdleTime=5m`, Eco Modus friendly):
- **Client-side worst-case connections:** At steady-state HA (`2` replicas × `16` DB services × `10` MaxConns) = **up to `320` client connections**, surging to **`~500–800`** under HPA bursts, Eco Modus `0 → N` simultaneous tier wakes, and ephemeral `migrate`/`gdpr-sweep` Jobs.
- **Built-in PgBouncer (`transaction` pooling on port `6432`) — Critical Multi-Role Sizing Insight:** Because PrincessPink enforces **12 distinct runtime PostgreSQL roles** across the 9 schemas, PgBouncer maintains **one server-side pool per `(database, role)` pair**. Setting `pgbouncer.default_pool_size = 10–15` per role caps total backend PostgreSQL sessions cleanly around **`120–180` active backends** (well under `Standard_D4ds_v5`'s `1,718` `max_connections` limit!) while preventing any single noisy schema (such as `stats_reader_app` during concurrent Scientist queries) from exhausting connections needed by `user_admin_app`, `character_registry_app`, or `economy_app`.
- **`pgx/v5` + PgBouncer Transaction-Pooling Note:** Configure `pgbouncer.max_prepared_statements` (`>= 100` in PgBouncer 1.21+) or set `pgx.QueryExecModeCacheDescribe` / `simple_protocol` on transaction-pooled DSNs (port `6432`) so prepared statements never collide across multiplexed backend sessions; run ephemeral `<schema>_migrator` DDL Jobs directly on port `5432`.
- **Encryption & PostgreSQL 19 Overhead Factors (`ADR-0001`, `ADR-0024`):**
  1. **Incompressible `ppenc1` AEAD `BYTEA` Columns:** Column-encrypted payloads (`email_enc`, `body_enc`, `name_enc`, `character_attribute_history.*_enc`, `outbox_events.payload_enc`) add 34–46 bytes of envelope overhead and are high-entropy (incompressible by TOAST/LZ4), increasing working-set RAM and WAL write bytes by ~20–35% vs. plaintext tables—making generous `shared_buffers` (16 GiB+ RAM in `prod`) and tunable IOPS essential.
  2. **PostgreSQL 19 Auto-Scaling AIO & `REPACK (CONCURRENTLY)`:** `io_method = worker` (`io_min_workers = 2`, `io_max_workers = 8`), parallel autovacuum, and lock-free `REPACK (CONCURRENTLY)` during online key rotation benefit directly from **≥ 4 dedicated vCores** and **Premium SSD v2** storage so maintenance never starves OLTP queries.

#### 3. Recommended Azure Flexible Server Instance Types (`swedencentral`)

> **Regional SKU Check for `swedencentral`:** Prefer **General Purpose / Memory Optimized Intel v5 (`Standard_D*ds_v5` / `Standard_E*ds_v5`)** with **Premium SSD v2** (independently tunable IOPS/throughput without buying terabytes of unused disk!) and **Built-in PgBouncer**. Note that **Burstable (`B`-series) SKUs do NOT support Built-in PgBouncer or Zone-Redundant HA** and must never be used in `prod`; also verify AMD (`D*ads_v5`) or Confidential VM PostgreSQL availability in `swedencentral` via `az postgres flexible-server list-skus` before relying on them.

| Environment / Stage | Recommended SKU (Tier) | Compute & RAM | `max_connections` & PgBouncer | Storage & HA (`swedencentral`) | Workload Capacity & Benchmark Fit | Rough Monthly Cost |
| :--- | :--- | :---: | :---: | :--- | :--- | :---: |
| **`dev`** *(Cloud Dev / Testing)* | **`Standard_B2ms`** *(Burstable)* *(or `Standard_D2ds_v5` if testing PgBouncer)* | 2 vCores · 8 GiB RAM | ~340 *(no built-in PgBouncer on Burstable)* | 32–64 GiB Premium SSD v1/v2 · Single-AZ · **Stop when idle** | Single-digit dev/CI users, schema migration & Stage 8 testing; insufficient for sustained `stats-*` or load tests. | **~$15–$55/mo** *(stopped off-hours)* |
| **`staging`** *(Pre-Prod / Eco SLO Verification)* | **`Standard_D2ds_v5`** *(General Purpose)* | 2 vCores · 8 GiB RAM | ~859 · **Built-in PgBouncer (`6432`)** | 64–128 GiB **Premium SSD v2** (`3,000 IOPS`, `125 MB/s`) · Single-AZ | Full 9-schema parity, PgBouncer validation, Eco Modus wake testing, and up to ~50–150 concurrent users / 1–5 active Groups. | **~$130–$170/mo** |
| **`prod` — Launch Baseline *(Recommended)*** | **`Standard_D4ds_v5`** *(General Purpose)* | **4 vCores · 16 GiB RAM** | **~1,718 · Built-in PgBouncer (`6432`)** | 128–256 GiB **Premium SSD v2** (`3,000–5,000 IOPS`, `150–200 MB/s`) · **Zone-Redundant HA (3 AZs)** · Geo-backup (`swedensouth`) | **Optimal launch sweet spot:** keeps all 9 schemas' hot OLTP indexes & `ppenc1` rows >99% RAM-resident (`~4 GiB shared_buffers` + `~10 GiB` OS cache), handles 16 DB services + HPA + Eco wakes + PG 19 AIO/autovacuum + `stats-*` queries cleanly for **~150–600 concurrent active users / 10–30 active Groups**. | **~$520–$650/mo** *(Zone HA)* · *(~$270–$330/mo single-AZ beta)* |
| **`prod` — Growth / Heavy Lineage & Science** | **`Standard_D8ds_v5`** *(or **`Standard_E4ds_v5`** 4 vC / 32 GiB RAM)* | 8 vCores · 32 GiB RAM *(or 4 vC · 32 GiB)* | ~3,438 · **Built-in PgBouncer (`6432`)** | 256–512 GiB **Premium SSD v2** (`6,000–8,000 IOPS`, `250 MB/s`) · **Zone-Redundant HA** + optional **Read Replica** for `stats_reader_app` | **500–2,000+ concurrent users / 30–100+ active Groups** and multi-year `character_attribute_history` / `economy.ledger_postings` / `stats.*` datasets (paired with Phase 5 range partitioning). | **~$700–$1,200/mo** |

#### 4. Target Performance Benchmarks & Scale-Up Triggers (Phase 5 Verification)

Validate these concrete benchmark SLOs during Phase 5 load & chaos testing (and wire Azure Monitor alerts on the scale-up triggers):

- **OLTP Point Reads & Short Writes (`user-admin`, `character-registry`, `economy-service`, `chat-service`):** **p95 `< 10 ms`**, **p99 `< 25 ms`**.
- **Multi-Row Transactional Locks & Recursive Lineage (`ValidateSimulationPairAndTimelines`, double-entry `PurchaseItem`/`SendPlayerTransfer`, bounded `WITH RECURSIVE ... CYCLE`):** **p95 `< 25–40 ms`**.
- **Analytical `stats.*` Queries (5 `stats-*` calculators):** Snapshot hits (`stats.computed_snapshots`) **`< 10 ms`**; cold cache-miss biostatistical scans **`< 250–500 ms` p95**.
- **Health Guardrails & Automatic Scale-Up Triggers:**
  1. **OLTP Buffer Cache Hit Ratio `< 99%`** over 15 min → scale up RAM (**`D4ds_v5` → `E4ds_v5` [32 GiB]** or **`D8ds_v5`**) so incompressible `ppenc1` rows stay in RAM.
  2. **Sustained CPU `> 60–65%`** during normal play (or `stats-*` scans elevating OLTP p95 `> 20 ms`) → scale **`D4ds_v5` → `D8ds_v5`** and/or add an **async Read Replica** exclusively for `stats_reader_app` (isolating analytical Scientist queries completely from the primary writer!).
  3. **Storage IOPS or Throughput `> 70%`** of provisioned Premium SSD v2 limits → dial up Premium SSD v2 IOPS/MBps online (zero downtime, no storage-size bloat).
  4. **PgBouncer `cl_waiting > 0` sustained** → audit per-role `default_pool_size` across the 12 runtime roles and verify `DB_POOL_MIN_CONNS=0` / short transaction lifetimes.

### 6.4 Register Azure Resource Providers

Fresh Azure subscriptions do not enable all resource types by default. Register every Resource Provider PrincessPink uses once so Phase 5 IaC doesn't fail mid-run:

```bash
for provider in \
  Microsoft.ContainerService \
  Microsoft.ContainerRegistry \
  Microsoft.DBforPostgreSQL \
  Microsoft.KeyVault \
  Microsoft.Storage \
  Microsoft.Network \
  Microsoft.Cdn \
  Microsoft.ManagedIdentity \
  Microsoft.Compute \
  Microsoft.OperationalInsights \
  Microsoft.Insights \
  Microsoft.Monitor; do
  az provider register --namespace "${provider}"
done

# Check registration status (wait until all show "Registered")
az provider list --query "[?registrationState=='Registering'].{Provider:namespace,State:registrationState}" --output table
```

### 6.5 Check & Request VM vCPU Quotas Early

Brand-new Azure subscriptions often start with low regional vCPU quotas (for example, 4–10 vCPUs total). PrincessPink has **12 AKS subnets** (`snet-aks-system` + `snet-ingress` + 10 workload subnets). Even with **Eco Modus `DEEP_ECO`** (`minCount = 0` on idle pools), Tier 0 Core plus active pods need comfortable headroom—and **quota increases can take 1–3 business days**.

```bash
REGION="swedencentral"
az vm list-usage --location "${REGION}" --output table | grep -iE 'Total Regional vCPUs|Standard D|Standard B|Cobalt|Ampere'
```

- [ ] Request at least **`32–64 Total Regional vCPUs`** (plus matching `Standard DSv5` / `Standard Dpsv5` ARM64 / `Standard Bsv2` family quota) via **Azure Portal → Quotas → Compute** for `swedencentral` across `dev`/`staging`/`prod`.
- [ ] Prefer VM sizes that support **Ephemeral OS Disks** (`cache` or `temp` disk large enough for OS image) so Eco Modus `DEEP_ECO` node pools wake up in `<= 90 s` ([`ADR-0018`](architecture/ADR-0018-eco-modus-on-demand-microservice-activation.md)).
- [ ] Remember PrincessPink publishes both **`linux/amd64`** and **`linux/arm64`** Linux images ([`ADR-0023`](architecture/ADR-0023-linux-binaries-only-for-dev-test-and-prod.md)), so you can run cost-efficient Azure Cobalt/Ampere ARM64 or standard x86_64 Linux node pools!

### 6.6 Plan Resource Groups & Terraform Remote State Storage

Decide your clean naming scheme up front (exact names referenced in `SysAdminAzureConfig` and [`ADR-0016`](architecture/ADR-0016-technical-system-administration.md)):

| Purpose | Recommended Name | Notes |
| :--- | :--- | :--- |
| **Shared Platform / ACR / IaC State** | `rg-princesspink-shared` | Holds shared Private ACR (if shared across envs) and Terraform remote state Storage Account. |
| **Cloud Dev Environment** | `rg-princesspink-dev` | First environment to build & test; `SYSADMIN_AZURE_RESOURCE_GROUP=rg-princesspink-dev`. |
| **Cloud Staging Environment** | `rg-princesspink-staging` | Pre-prod gate running Stage 8 `setup-verify` and Eco Modus SLO tests. |
| **Cloud Production Environment** | `rg-princesspink-prod` | Live community environment; `SYSADMIN_AZURE_RESOURCE_GROUP=rg-princesspink-prod`. |

- [ ] **If using Terraform in Phase 5:** Plan a dedicated Storage Account + container (`tfstate`) in `rg-princesspink-shared` (TLS 1.3 minimum, `allowBlobPublicAccess = false`, versioning & soft-delete enabled, Entra ID RBAC auth) so Terraform state is locked and never lost on a laptop.

### 6.7 Plan Your VNet CIDR Map (All 14 Subnets + Optional Access Subnets)

Per [`ADR-0012`](architecture/ADR-0012-private-subnet-isolation-and-encrypted-cloud-communication.md) and [`docs/SETUP.md`](SETUP.md) Stage 1, **every Kubernetes namespace has its own 1:1 non-overlapping private subnet**. Because `character-sheet` hosts `character-registry`, `economy-service`, `sheet-aggregator`, `gamification-service`, and **54 `attr-*` microservices**, and `simulation` hosts **18 `sim-*` microservices**, those two subnets need big IP ranges!

Here is a ready-to-use non-overlapping **`10.42.0.0/16`** plan for one environment (use separate VNets such as `10.41.0.0/16` for `dev`, `10.42.0.0/16` for `staging`, `10.43.0.0/16` for `prod` if you ever peer them):

| # | Subnet Name | K8s Namespace | Suggested CIDR | Why This Size / Special Azure Rule |
| :---: | :--- | :--- | :--- | :--- |
| 1 | `snet-ingress` | `ingress` | `10.42.0.0/26` (64 IPs) | Edge Ingress / Application Gateway for Containers (sole bridge from Azure Front Door). |
| 2 | `snet-frontend` | `frontend` | `10.42.1.0/24` (256 IPs) | 7 stateless `frontend-*` + `portrait-renderer` pods with HPA autoscaling. |
| 3 | `snet-website` | `website` | `10.42.2.0/26` (64 IPs) | `website-service`. |
| 4 | `snet-user-admin` | `user-admin` | `10.42.2.64/26` (64 IPs) | Always-On Tier 0 `user-admin` pods + `migrate`/`bootstrap`/`gdpr-sweep` Jobs. |
| 5 | `snet-chat` | `chat` | `10.42.3.0/25` (128 IPs) | `chat-service` + `chat-world-registry` + HPA. |
| 6 | **`snet-character-sheet`** | `character-sheet` | **`10.42.8.0/22` (1,024 IPs)** | **Largest pod count:** `character-registry`, `economy-service`, `sheet-aggregator`, `gamification-service`, and **54 `attr-*` services** (incl. `attr-wallet-balance`) + HPA + rolling-update surge! |
| 7 | **`snet-simulation`** | `simulation` | **`10.42.12.0/22` (1,024 IPs)** | **18 `sim-*` services** + burst scaling + StatefulSets. |
| 8 | `snet-statistics` | `statistics` | `10.42.4.0/24` (256 IPs) | `frontend-science` + 7 `stats-*` services (Eco Tier 1). |
| 9 | `snet-messaging` | `messaging` | `10.42.2.128/26` (64 IPs) | Disk-encrypted NATS JetStream cluster (`R=3` in prod). |
| 10 | `snet-observability` | `observability` | `10.42.5.0/25` (128 IPs) | OTel Collector, Prometheus, `eco-orchestrator`. |
| 11 | **`snet-sysadmin`** | `sysadmin` | `10.42.2.192/26` (64 IPs) | Private ILB + `frontend-sysadmin` + `sysadmin-service` + ephemeral `sysadmin-azcli-runner` Jobs. **Zero inbound from public edge!** |
| 12 | `snet-aks-system` | `kube-system` | `10.42.6.0/24` (256 IPs) | CoreDNS, Cilium, `cert-manager`, Key Vault CSI Driver, AKS **KEDA**. |
| 13 | `snet-postgresql` | *(PaaS)* | `10.42.7.0/27` (32 IPs) | **Delegated** to `Microsoft.DBforPostgreSQL/flexibleServers` (zero public access). |
| 14 | `snet-private-endpoints` | *(PaaS)* | `10.42.7.128/25` (128 IPs) | Private Endpoints for ACR, Key Vault Premium, Blob Storage, AMPLS. |
| *Opt.* | `AzureBastionSubnet` | *(PaaS)* | `10.42.16.0/26` (64 IPs) | **Exact Azure-required subnet name** if deploying Azure Bastion. |
| *Opt.* | `GatewaySubnet` | *(PaaS)* | `10.42.16.64/27` (32 IPs) | **Exact Azure-required subnet name** if deploying Azure P2S VPN Gateway. |
| *Opt.* | `snet-gh-runners` | *(Runners)* | `10.42.16.128/26` (64 IPs) | Dedicated subnet for VNet-integrated / self-hosted GitHub Actions runners ([§2.3 Trap #2](#23-two-critical-traps-that-catch-beginners)). |

### 6.8 Choose How You Will Reach Private AKS & SysAdmin (`snet-sysadmin`)

Because PrincessPink **forbids** public AKS Kubernetes API endpoints and public `/admin/system/*` access ([`ADR-0012`](architecture/ADR-0012-private-subnet-isolation-and-encrypted-cloud-communication.md), [`ADR-0016`](architecture/ADR-0016-technical-system-administration.md)), choose **at least one** private operator access path before Phase 5 starts:

- [ ] **Option 1 — Azure Bastion (+ small Linux jumpbox VM in VNet):** Easiest to start; **Bastion Developer** tier is low/free in supported regions and lets you tunnel/SSH into a private Linux jumpbox to run `kubectl`/`helm` and view `https://admin.internal.princesspink.<env>`.
- [ ] **Option 2 — Azure VPN Gateway (Point-to-Site with Microsoft Entra ID auth):** Lets your own local Linux workstation connect cleanly to private `kubectl` and private `https://admin.internal.princesspink.<env>` over WireGuard/OpenVPN. (~$140+/mo continuous).
- [ ] **Option 3 — VNet-Integrated GitHub Actions Runner (for CI/CD):** Needed once ACR and Private AKS have public access disabled so `release-service.yml`, `security.yml`, and Phase 5 deploy workflows can push images and apply Helm charts privately without exposing ACR/AKS publicly!

### 6.9 Provision Private Azure Container Registry (ACR) — *Early Phase 5 First Gate*

ACR is the **first Azure resource** you need in Phase 5 ([`docs/ROADMAP.md` §2.1](ROADMAP.md#21-azure-acr--azure-aks-access-requirements-across-phases-05)).

- [ ] **Choose an ACR name matching `.github/workflows/release-service.yml`'s strict regex:**
  - **5–50 lowercase letters and numbers ONLY (`^[a-z0-9]{5,50}$`)** — NO hyphens `-`, NO underscores `_`, globally unique across Azure!
  - Example: `princesspinkacr` → login server is `princesspinkacr.azurecr.io`.
- [ ] **Select SKU = `Premium`:** Required for **Private Endpoints** (`snet-private-endpoints`) and **Customer-Managed Key (CMK)** encryption at rest ([`ADR-0024`](architecture/ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md)).
- [ ] **Keep Admin User DISABLED (`--admin-enabled false`):** Never turn on static ACR admin passwords; GitHub uses keyless OIDC and AKS uses Managed Identity `AcrPull`.
- [ ] **Network rule transition plan:** If you create ACR early before setting up VNet-integrated GitHub runners ([§2.3 Trap #2](#23-two-critical-traps-that-catch-beginners)), understand that `ubuntu-latest` GitHub-hosted runners need temporary network reachability to test `release-service.yml` pushes—and once VNet-integrated runners are up in Phase 5, flip ACR `public-network-enabled` to `false` with Private Endpoint only!

Example Azure CLI command to create the shared Resource Group and ACR (run on Linux after choosing your unique `<acrname>`):

```bash
REGION="swedencentral"
RG_SHARED="rg-princesspink-shared"
ACR_NAME="princesspinkacr"   # Change to your globally unique 5-50 char lowercase alphanumeric name

az group create --name "${RG_SHARED}" --location "${REGION}"

az acr create \
  --resource-group "${RG_SHARED}" \
  --name "${ACR_NAME}" \
  --sku Premium \
  --admin-enabled false \
  --location "${REGION}"
```

*(CMK encryption from Azure Key Vault Premium and the `snet-private-endpoints` Private Endpoint are bound onto this ACR as part of Phase 5 Stage 1 Terraform/Bicep IaC alongside your Key Vault.)*

### 6.10 Create the GitHub Actions OIDC Identity & Trust Rule (Keyless Auth)

Follow these exact steps to create the keyless OIDC identity used by `.github/workflows/release-service.yml` and `.github/workflows/security.yml`:

#### Step 1: Create a User-Assigned Managed Identity for GitHub Actions ACR Publishing

```bash
RG_SHARED="rg-princesspink-shared"
REGION="swedencentral"
GH_IDENTITY_NAME="id-princesspink-github-acr"

az identity create \
  --resource-group "${RG_SHARED}" \
  --name "${GH_IDENTITY_NAME}" \
  --location "${REGION}"

# Print the Client ID (this goes into GitHub Secret AZURE_CLIENT_ID!)
az identity show \
  --resource-group "${RG_SHARED}" \
  --name "${GH_IDENTITY_NAME}" \
  --query "{clientId:clientId, principalId:principalId}" \
  --output json
```

#### Step 2: Grant Least-Privilege Permissions on ACR ONLY (Never Subscription Owner!)

```bash
ACR_ID="$(az acr show --name "${ACR_NAME}" --resource-group "${RG_SHARED}" --query id --output tsv)"
PRINCIPAL_ID="$(az identity show --name "${GH_IDENTITY_NAME}" --resource-group "${RG_SHARED}" --query principalId --output tsv)"

# Allows release-service.yml to push multi-arch images AND security.yml to scan/pull tags
az role assignment create \
  --assignee-object-id "${PRINCIPAL_ID}" \
  --assignee-principal-type ServicePrincipal \
  --role "AcrPush" \
  --scope "${ACR_ID}"

az role assignment create \
  --assignee-object-id "${PRINCIPAL_ID}" \
  --assignee-principal-type ServicePrincipal \
  --role "AcrPull" \
  --scope "${ACR_ID}"
```

*(Note: When Phase 5 adds AKS/Terraform GitOps deployment workflows, create **separate** environment-scoped Managed Identities—such as `id-princesspink-github-deploy-dev`, `id-princesspink-github-deploy-staging`, and `id-princesspink-github-deploy-prod`—each scoped strictly to its own `rg-princesspink-<env>` Resource Group and bound strictly to its matching GitHub Environment!)*

#### Step 3: Add Federated Identity Credentials (The OIDC Trust Rules)

First, check what exact OIDC `subject` format your repository uses (GitHub repositories created after mid-July 2026 may default to immutable numeric-ID subject formats; also remember [§2.3 Trap #1](#23-two-critical-traps-that-catch-beginners) about tag pushes!).

You need OIDC trust for **both** scenarios:
1. **`main` branch runs** (`security.yml` weekly/manual `trivy-acr` scans AND `release-service.yml` `workflow_dispatch` with `publish_tagged=true` on `main`):
   - **Issuer:** `https://token.actions.githubusercontent.com`
   - **Audience:** `api://AzureADTokenExchange`
   - **Subject:** `repo:ladrost/princesspink:ref:refs/heads/main`

   ```bash
   az identity federated-credential create \
     --name "github-main-branch" \
     --identity-name "${GH_IDENTITY_NAME}" \
     --resource-group "${RG_SHARED}" \
     --issuer "https://token.actions.githubusercontent.com" \
     --subject "repo:ladrost/princesspink:ref:refs/heads/main" \
     --audiences "api://AzureADTokenExchange"
   ```

2. **Service tag pushes (`*/v*.*.*` in `release-service.yml`):**
   - **Option A (Recommended — GitHub Environment `acr-publish`):**
     Create a GitHub Environment named `acr-publish` ([§7.3](#73-create-github-environments--approval-gates)), add `environment: acr-publish` to the `publish` job in `.github/workflows/release-service.yml` during Extraordinary Phase 4.5 (or early Phase 5 before tag publishing), and create this exact Federated Credential:

     ```bash
     az identity federated-credential create \
       --name "github-env-acr-publish" \
       --identity-name "${GH_IDENTITY_NAME}" \
       --resource-group "${RG_SHARED}" \
       --issuer "https://token.actions.githubusercontent.com" \
       --subject "repo:ladrost/princesspink:environment:acr-publish" \
       --audiences "api://AzureADTokenExchange"
     ```

   - **Option B (Alternative — Entra ID Flexible Federated Identity Credential for Tag Wildcards):**
     If your Entra ID tenant supports **Flexible Federated Identity Credentials** and you do not want an `environment:` on `publish`, configure a Flexible Federated Credential matching `claims['sub'] matches 'repo:ladrost/princesspink:ref:refs/tags/*' and claims['repository_id'] eq '<YOUR_NUMERIC_GITHUB_REPO_ID>'` (you can check `<YOUR_NUMERIC_GITHUB_REPO_ID>` via `gh api repos/ladrost/princesspink --jq .id`).

### 6.11 Plan the Dedicated Runtime SysAdmin Identity (`id-princesspink-sysadmin-<env>`)

Per [`ADR-0016`](architecture/ADR-0016-technical-system-administration.md) and [`libs/config/transport.go`](../libs/config/transport.go) (`SysAdminAzureConfig`), `sysadmin-service` and `sysadmin-azcli-runner` must **never** reuse the GitHub Actions identity or game-pod identities. During Phase 5 Stage 1 IaC, you will provision:

- [ ] **One User-Assigned Managed Identity per environment:** `id-princesspink-sysadmin-dev`, `id-princesspink-sysadmin-staging`, `id-princesspink-sysadmin-prod`.
- [ ] **AKS Workload Identity federation** on Kubernetes ServiceAccounts inside namespace `sysadmin` (`snet-sysadmin`).
- [ ] **Custom Azure RBAC Role (`PrincessPink Technical SysAdmin Operator`)** scoped strictly to `rg-princesspink-<env>`:
  - **Allowed:** Read AKS/node-pool & bounded scale, read PostgreSQL health/backups & trigger backup/non-destructive clone, read Monitor/Log Analytics, read ACR inventory, read Blob container metadata/policies, rotate designated JWT/TLS keys, purge Front Door static cache / toggle maintenance.
  - **Explicitly Denied (`NotActions` / `NotDataActions`):** `Microsoft.Authorization/roleAssignments/*`, resource-group/PostgreSQL deletion, `Microsoft.KeyVault/vaults/secrets/getSecret/action` (never reads raw secret/KEK values), `Microsoft.Storage/storageAccounts/blobServices/containers/blobs/read` & `delete` (never reads/deletes Egg-Reserve SQLite blobs), and `Microsoft.Network/virtualNetworks/*` / `networkSecurityGroups/write`.
- [ ] **Required `libs/config` env vars wired on `sysadmin-service` in cloud:**
  - `SYSADMIN_AZURE_PROVIDER=azure`
  - `SYSADMIN_AZURE_AUTH_MODE=workload_identity`
  - `SYSADMIN_AZURE_TENANT_ID`, `SYSADMIN_AZURE_CLIENT_ID`, `SYSADMIN_AZURE_SUBSCRIPTION_ID`, `SYSADMIN_AZURE_RESOURCE_GROUP`
  - `REQUIRE_ADMIN_MFA=true` *(and `SYSADMIN_REQUIRE_DUAL_APPROVAL=true` in `prod` if `>= 2` `SYSTEM_ADMIN` accounts exist)*

### 6.12 Prepare Your Azure Key Vault Premium Secrets, CMKs & KEK Inventory

**Architectural Decision ([`ADR-0024`](architecture/ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md)):** PrincessPink uses **Azure Key Vault Premium** (`--sku premium`, **FIPS 140-3 Level 3 HSM-backed keys** + Secrets + Certificates in one private vault per environment, accessed exclusively via `snet-private-endpoints` Private Endpoint with Azure RBAC authorization and `publicNetworkAccess: Disabled`) instead of single-tenant **Managed HSM**, saving >$27,000/yr per environment while retaining identical hardware-backed CMK security and full four-layer post-quantum defense-in-depth (`hpke.MLKEM1024P384()`, `ppenc1` AEAD, `ML-DSA-65`, PQ Hybrid TLS 1.3).

Every secret and application Root KEK in PrincessPink is mounted into pods as a file (`*_FILE`) via the **Azure Key Vault Secrets Store CSI Driver**—**never** as plaintext Kubernetes env vars or committed to Git ([`ADR-0006`](architecture/ADR-0006-shared-configuration-library.md), [`ADR-0017`](architecture/ADR-0017-system-setup-and-bootstrap-process.md), [`ADR-0024`](architecture/ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md)).

Plan to generate/provision these per-environment items into **Azure Key Vault Premium** during Phase 5 Stages 1–2 (comparing against local synthetic equivalents in [`deploy/local/init-secrets.sh`](../deploy/local/init-secrets.sh)):

- [ ] **9 Isolated PostgreSQL Schema Root KEKs** *(never shared across namespaces!)*:
  1. `USER_ADMIN_KEK_FILE` (`user-admin` namespace)
  2. `WEBSITE_KEK_FILE` (`website` namespace)
  3. `CHAT_KEK_FILE` (`chat` namespace)
  4. `CHARACTER_REGISTRY_KEK_FILE` (`character-sheet` namespace — `character-registry`)
  5. `ECONOMY_KEK_FILE` (`character-sheet` namespace — `economy-service`, [`ADR-0026`](architecture/ADR-0026-ingame-currency-love-pound-pricing-child-support-and-economy.md))
  6. `GAMIFICATION_KEK_FILE` (`character-sheet` namespace — `gamification-service`)
  7. `SIM_CLOCK_KEK_FILE` (`simulation` namespace — `sim-clock`)
  8. `STATS_KEK_FILE` (`statistics` namespace — `stats-*`)
  9. `SYSADMIN_KEK_FILE` (`sysadmin` namespace — `sysadmin-service`)
- [ ] **SQLite Gamete Artifact Root KEK:** `SQLITE_GAMETES_KEK_FILE` (`simulation` & `character-registry` only).
- [ ] **Two Cryptographically Independent `>= 384-bit` (48-byte+) HMAC Keys:**
  - `USER_ADMIN_BIDX_KEY_FILE` (email blind index in `user-admin` — `libs/config` rejects reusing `USER_ADMIN_KEK_FILE`!)
  - `STATS_HMAC_PEPPER_FILE` (`stats-ingestor` cohort subject de-identification in `statistics`)
- [ ] **Quantum-Safe JWT Signing Key:** `JWT_SIGNING_KEY_FILE` (FIPS 204 `ML-DSA-65` private PEM + optional `JWT_TRANSITIONAL_ED25519_KEY_FILE` in `user-admin`).
- [ ] **NATS JetStream Encryption & Auth:** `NATS_JETSTREAM_KEY_FILE` (256-bit disk key in `messaging`) + per-namespace `NATS_CREDS_FILE` & mTLS certs.
- [ ] **PostgreSQL 19+ Dual Credentials (or Entra ID Tokens):** Separate `<schema>_migrator` (ephemeral DDL Jobs only) and `<schema>_app` (runtime DML pods only) credentials for all 9 schemas (`DB_PASSWORD_FILE` / `DB_AUTH_MODE=entra_id`).
- [ ] **SMTP Credential:** `SMTP_PASSWORD_FILE` (`user-admin` only).
- [ ] **Ephemeral Stage 5 Bootstrap Secrets (`user-admin bootstrap` Job ONLY):**
  - `BOOTSTRAP_ADMIN_EMAIL_FILE`
  - `BOOTSTRAP_ADMIN_PASSWORD_FILE` (CSPRNG **`>= 20` characters** enforced fail-fast in cloud by `services/user-admin/internal/config/config.go`!)
  - **Reminder:** **Immediately purge `BOOTSTRAP_ADMIN_PASSWORD` from Key Vault right after Stage 7 first login!**
- [ ] **HSM-Backed Customer-Managed Keys (CMKs)** in **Azure Key Vault Premium** (`RSA-HSM`, FIPS 140-3 Level 3) for Azure Disk Encryption Sets (AKS OS/Ephemeral/Managed Disks), PostgreSQL 19+ Flexible Server Double Encryption, ACR Premium, and Blob Storage (`egg-reserves` & `ejaculation-cohorts`).
- [ ] **Key Vault Premium Safety Settings:** Set `--sku premium`, `--enable-rbac-authorization true`, `--public-network-access Disabled` (Private Endpoint in `snet-private-endpoints`), **Soft-Delete (`>= 90 days` in `prod`)**, **Purge Protection (`enabled = true`)**, **Key Vault key backups (`az keyvault key backup`) / BYOK** for HSM-backed CMKs, and an **offline encrypted escrow backup** of the 9+1 application-level `ML-KEM-1024` Root KEKs stored safely offline!

### 6.13 Edge Checklist for Azure Front Door (`>= 16 KiB` Buffers & Pre-Launch Hold)

When configuring Azure Front Door in Phase 5 Stage 1, verify these four PrincessPink-specific settings ([`ADR-0010`](architecture/ADR-0010-user-admin-auth-rbac-and-group-management.md), [`ADR-0013`](architecture/ADR-0013-static-website-service-and-public-results-presentation.md), [`ADR-0016`](architecture/ADR-0016-technical-system-administration.md), [`docs/SETUP.md`](SETUP.md)):

- [ ] **Header Buffer Limit `>= 16 KiB`:** Quantum-safe `ML-DSA-65` JWTs are ~4.6 KiB; default 4–8 KiB proxy header buffers will break logins with `502`/`431`! Configure `>= 16 KiB` across Front Door, `snet-ingress`, and `frontend-gateway`.
- [ ] **Block `/admin/system` & `/admin/system/*` at Public Edge:** Return **`404 Not Found`** unconditionally on public Azure Front Door so Technical System Administration exists strictly behind your Private ILB in `snet-sysadmin`.
- [ ] **No Caching on Auth or Logged-In Routes:** Only `/`, `/imprint`, `/privacy`, and immutable `/static/*` may be edge-cached; respect `Cache-Control: private, no-store` on `/auth/*` and all authenticated pages.
- [ ] **Pre-Launch Hold:** Keep Azure Front Door restricted (operator IP allow-list or `503` maintenance page) until Stage 8 `make setup-verify` passes 100%!

---

## 7. GitHub Preparation (Step-by-Step)

In your GitHub repository (`https://github.com/ladrost/princesspink`), go to **`Settings`** (top navigation tab of the repo) and configure every item below.

### 7.1 Add Repository Secrets

Navigate to **`Settings` → `Secrets and variables` → `Actions` → `Secrets` tab → `New repository secret`** and verify/add:

| Exact Secret Name | Required By | What Value to Paste | Notes |
| :--- | :--- | :--- | :--- |
| **`AZURE_CLIENT_ID`** | `release-service.yml`, `security.yml` | `clientId` UUID of `id-princesspink-github-acr` ([§6.10](#610-create-the-github-actions-oidc-identity--trust-rule-keyless-auth)) | Not a password—identifies the Entra ID Managed Identity. |
| **`AZURE_TENANT_ID`** | `release-service.yml`, `security.yml` | Your Entra ID `tenantId` UUID ([§6.1](#61-create-subscription-find-your-three-core-uuids--set-billing-alerts)) | Found via `az account show`. |
| **`AZURE_SUBSCRIPTION_ID`** | `release-service.yml`, `security.yml` | Your Azure `subscriptionId` UUID ([§6.1](#61-create-subscription-find-your-three-core-uuids--set-billing-alerts)) | Found via `az account show`. |
| **`QODANA_TOKEN`** | `ci.yml` (`qodana` job) | Your Qodana Cloud project token ([§5.5](#55-third-party-ci-token--maintainer-signing-key)) | Already needed for Phase 1–4 CI; confirm it hasn't been revoked or expired. |

> **Do NOT Add Static Azure Passwords:** Never create `AZURE_CREDENTIALS`, `AZURE_CLIENT_SECRET`, or ACR admin passwords in GitHub Secrets. All workflows use keyless `id-token: write` OIDC ([`ADR-0009`](architecture/ADR-0009-github-actions-ci-cd.md)).

### 7.2 Add Repository Variables

Navigate to **`Settings` → `Secrets and variables` → `Actions` → `Variables` tab → `New repository variable`**:

| Exact Variable Name | Required By | Example Value | Validation Rule in Workflows |
| :--- | :--- | :--- | :--- |
| **`AZURE_ACR_LOGIN_SERVER`** | `release-service.yml` (`publish`), `security.yml` (`trivy-acr`) | `princesspinkacr.azurecr.io` | Must be lowercase, no `https://`, and prefix before `.` must match `^[a-z0-9]{5,50}$` (no hyphens!). **Leaving this empty keeps workflows safely in dry-run mode.** |

### 7.3 Create GitHub Environments & Approval Gates

Navigate to **`Settings` → `Environments` → `New environment`**:

- [ ] **`acr-publish`** *(recommended early in Phase 5, paired with adding `environment: acr-publish` to the `publish` job in `.github/workflows/release-service.yml`)*:
  - **Deployment branches and tags:** Restrict to `main` and tag patterns `*/v*.*.*`.
  - Solves the Azure OIDC exact-`subject` constraint across all 40+ services cleanly ([§2.3 Trap #1](#23-two-critical-traps-that-catch-beginners)).
- [ ] **`dev`**:
  - Environment-scoped `AZURE_CLIENT_ID` (if deploying `dev` AKS automatically via separate deploy identity `id-princesspink-github-deploy-dev`), plus variables `AZURE_RESOURCE_GROUP=rg-princesspink-dev`, `AKS_CLUSTER_NAME=aks-princesspink-dev`, `ENVIRONMENT=dev`.
  - Deployment branch rule: `main`.
- [ ] **`staging`**:
  - Environment-scoped `AZURE_CLIENT_ID` (`id-princesspink-github-deploy-staging`), `AZURE_RESOURCE_GROUP=rg-princesspink-staging`, `AKS_CLUSTER_NAME=aks-princesspink-staging`, `ENVIRONMENT=staging`.
  - Optional: 1 required reviewer + 5-minute wait timer.
- [ ] **`production`** (or `prod`):
  - **Required reviewers:** Add yourself (`@ladrost` / trusted maintainers) so **nobody** can push code directly to live production without manual human click approval!
  - **Deployment branches and tags:** Restrict strictly to `main` and `<service>/v*.*.*` release tags.
  - Environment-scoped `AZURE_CLIENT_ID` (`id-princesspink-github-deploy-prod`) that has RBAC **strictly on `rg-princesspink-prod`** (a `dev` workflow can never touch `prod`!).

### 7.4 Verify GitHub Actions Permissions

Navigate to **`Settings` → `Actions` → `General`**:

- [ ] **Actions permissions:** Allow enterprise/verified creators + SHA-pinned third-party actions *(all PrincessPink workflows already pin every action by full 40-character Git commit SHA)*.
- [ ] **Workflow permissions:** Select **`Read repository contents and packages permissions`** (least privilege; `release-service.yml` and `security.yml` already declare explicit `id-token: write`, `attestations: write`, and `security-events: write` only on the narrow jobs that need them).
- [ ] **Fork pull request workflows:** Keep standard strict fork approval for external contributors so fork PRs cannot access secrets or OIDC tokens (`ci.yml` already guards Qodana safely on fork PRs).

### 7.5 Enable GitHub Code Security & Vulnerability Features

Navigate to **`Settings` → `Code security and analysis`** and turn ON:

- [ ] **Dependency graph** *(On)*
- [ ] **Dependabot alerts** & **Dependabot security updates** *(On — pairs with committed `.github/dependabot.yml` covering `gomod`, `docker`, and `github-actions`)*
- [ ] **Code scanning** *(On — receives `CodeQL Go`, `Qodana Go` SARIF, and `Trivy` multi-arch SARIF reports)*
- [ ] **Secret scanning** & **Push protection** *(On — blocks accidental commits of Azure keys, SMTP passwords, `.local/secrets/`, or PEM private keys before `git push` even succeeds!)*
- [ ] **Private vulnerability reporting** *(On — required by [`SECURITY.md`](../SECURITY.md))*

### 7.6 Configure Branch & Tag Protection Rulesets (Mandatory for Go Modules)

Navigate to **`Settings` → `Rules` → `Rulesets` → `New ruleset`**:

1. **Branch Ruleset for `main` (`New branch ruleset`):**
   - **Target branches:** Default branch (`main`)
   - [ ] **Restrict deletions** & **Block force pushes**
   - [ ] **Require a pull request before merging** (Require at least 1 approval + **Require review from Code Owners** — [`.github/CODEOWNERS`](../.github/CODEOWNERS) already sets `* @ladrost`)
   - [ ] **Require status checks to pass before merging:** Add the aggregate check **`CI`** (from `.github/workflows/ci.yml`, which cleanly validates `changes`, `go-check`, `qodana`, `proto`, `refdata`, `test-sim`, and `test-integration`)
2. **Tag Ruleset for Immutable Go Modules & Service Releases (`New tag ruleset`):**
   - **Target tags:** `libs/*/v*`, `tools/*/v*`, `*/v*.*.*`
   - [ ] **Restrict deletions** *(On — CRITICAL! Once a `libs/<name>/v*` tag hits Go's public `sum.golang.org` checksum database, deleting or moving it permanently breaks downstream builds!)*
   - [ ] **Block force pushes / updates** *(On — tags must never be rewritten; always fix forward with a higher SemVer)*
   - [ ] **Restrict creations** to repository admins / maintainers

> **GitHub Tag-Push Limit Reminder ([`docs/DEVELOPER_GUIDE.md` §10.3](DEVELOPER_GUIDE.md#103-github-actions-cicd-parity--independent-semver-releases)):** GitHub silently drops workflow triggers when you push **more than 3 tags in a single `git push`** (like `git push --tags`). Always push tags 1-by-1 using `make tag-push`!

### 7.7 Milestone & Phase 4.5 / Phase 5 Backlog Check

- [ ] Confirm GitHub Milestone **`Phase4.5 - Azure & GitHub Pre-Flight Preparation`** holds all authored & synced **`P4.5-*`** checklist tasks ([`docs/ROADMAP.md`](ROADMAP.md#phase-45-extraordinary-phase--azure--github-pre-flight-preparation)), and confirm GitHub Milestone **`Phase5 - Production Hardening on Azure AKS`** exists and houses open Phase 5 tracking issues (`#82` Setup automation, `#83` Eco Modus scale-to-zero, `#13` Private Technical SysAdmin, `#38` SysAdmin Guide, plus the **`P5-*`** task board authored prior to closing Phase 4.5).

---

## 8. Master Printable To-Do Checklist

Use this compact master list to track all **Extraordinary Phase 4.5 (`P4.5-*`)** deliverables and verify every prerequisite is closed before kicking off `P5-01`:

**External & Operator**
- [ ] Linux workstation/WSL2/VM ready with `az`, `terraform`/`bicep`, `kubectl`, `helm`, `docker buildx`, `go`
- [ ] Public domain owned (`AUTH_WEBAUTHN_RP_ID`, `WS_ALLOWED_ORIGINS`) + private sysadmin DNS naming chosen (`admin.internal.*`)
- [ ] EU/EEA SMTP relay chosen + SPF/DKIM/DMARC verified + sub-processor name noted
- [ ] Real **Imprint** (`/imprint`) & **GDPR Privacy Policy** (`/privacy`) texts drafted
- [ ] Exclusive `SYSTEM_ADMIN` email + MFA hardware/app + offline break-glass vault ready
- [ ] First volunteer `PLAYER` identified for initial `GAME_MASTER` nomination
- [ ] `QODANA_TOKEN` obtained from Qodana Cloud
- [ ] Cost budget & billing alerts verified (**Azure Key Vault Premium** selected over Managed HSM per [`ADR-0024`](architecture/ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md))

**Microsoft Azure**
- [ ] Subscription & Entra ID created; `AZURE_TENANT_ID` & `AZURE_SUBSCRIPTION_ID` recorded
- [ ] Monthly Azure Cost Management budget alerts created (50% / 80% / 100%)
- [ ] Target EU/EEA region **`swedencentral`** (Sweden Central; fallback `germanywestcentral` / `westeurope` if needed) verified for PostgreSQL 19+ Flexible Server, Intel v5 SKUs, AKS, and Key Vault Premium
- [ ] Azure Database for PostgreSQL 19+ Flexible Server SKU plan locked per [§6.3](#63-azure-database-for-postgresql-19-flexible-server-instance-sizing--benchmarks) (`dev`: `Standard_B2ms`; `staging`: `Standard_D2ds_v5`; `prod` launch: **`Standard_D4ds_v5`** + Zone-Redundant HA + Premium SSD v2 + Built-in PgBouncer port `6432`)
- [ ] All 12 Azure Resource Providers registered (`az provider register`)
- [ ] Regional vCPU quota increase requested/approved in `swedencentral` (`32–64+` vCPUs, Ephemeral OS Disk VM sizes)
- [ ] Resource Group names (`rg-princesspink-shared`, `-dev`, `-staging`, `-prod`) & Terraform state bucket planned
- [ ] 14-subnet CIDR map finalized (`snet-character-sheet` `/22`, `snet-simulation` `/22`, etc.)
- [ ] Private operator access method chosen (Bastion / Entra P2S VPN) & VNet-integrated GitHub runner plan decided
- [ ] Shared Private ACR (`Premium`, 5–50 lowercase alphanumeric chars, `--admin-enabled false`, in `swedencentral`) created
- [ ] GitHub Actions OIDC Managed Identity (`id-princesspink-github-acr`) created with `AcrPush`/`AcrPull` on ACR only + Federated Credentials (`main` + `acr-publish` environment or Flexible tags)
- [ ] Dedicated SysAdmin runtime identity (`id-princesspink-sysadmin-<env>`) & custom RG-scoped RBAC role planned (`ADR-0016`)
- [ ] Per-environment **Azure Key Vault Premium** inventory planned (`--sku premium`, FIPS 140-3 Level 3 `RSA-HSM` CMKs, 9 isolated schema KEKs incl. `ECONOMY_KEK_FILE`, `SQLITE_GAMETES_KEK_FILE`, `USER_ADMIN_BIDX_KEY_FILE`, `STATS_HMAC_PEPPER_FILE`, `JWT_SIGNING_KEY_FILE`, `NATS_JETSTREAM_KEY_FILE`, `SMTP_PASSWORD_FILE`, dual DB roles for all 9 schemas, ephemeral `BOOTSTRAP_ADMIN_*`, Azure RBAC, soft-delete `>= 90d`, purge protection, offline encrypted KEK escrow & CMK backups)
- [ ] Azure Front Door settings planned (`>= 16 KiB` header buffer for `ML-DSA-65` JWTs, `/admin/system*` → `404`, pre-launch hold until Stage 8 passes)

**GitHub (`ladrost/princesspink`)**
- [ ] Repository Secrets set: `AZURE_CLIENT_ID`, `AZURE_TENANT_ID`, `AZURE_SUBSCRIPTION_ID`, `QODANA_TOKEN` (no static Azure passwords!)
- [ ] Repository Variable set: `AZURE_ACR_LOGIN_SERVER` (`<acrname>.azurecr.io`)
- [ ] Environments created: `acr-publish`, `dev`, `staging`, `production` (with Required Reviewers on `production`)
- [ ] Actions default permissions set to Read-only; SHA-pinned actions enabled
- [ ] Code Security enabled: Dependabot, Code Scanning, Secret Scanning + Push Protection, Private Vulnerability Reporting
- [ ] Branch protection ruleset on `main` requiring PR + Code Owners + `CI` status check
- [ ] Tag protection ruleset blocking deletions & force-pushes on `libs/*/v*`, `tools/*/v*`, `*/v*.*.*`

---

## 9. Smoke-Test Dry-Run (Verify GitHub ↔ Azure OIDC + ACR Before AKS)

As soon as your ACR, Entra ID OIDC Managed Identity, GitHub Secrets, and `vars.AZURE_ACR_LOGIN_SERVER` are in place (even **before** provisioning AKS!), verify the GitHub ↔ Azure pipeline safely with a single microservice (`user-admin`):

1. **Test `release-service.yml` via `workflow_dispatch` on `main`:**
   - Open GitHub **`Actions`** → **`Release Service`** → **`Run workflow`**:
     - `Branch`: `main`
     - `service`: `user-admin`
     - `publish_tagged`: **`true`** *(Note: `user-admin` must have an already-pushed tag matching its `VERSION` file on `main`! If it does not, run `make tag SERVICE=user-admin && make tag-push SERVICE=user-admin` first, or run `workflow_dispatch` with `publish_tagged=false` to dry-run first.)*
   - Inspect the `publish` job summary and confirm:
     - `Verify downloaded artifacts and evaluate Azure OIDC ACR readiness` reports **`live ACR push enabled`**.
     - `Azure keyless OIDC login` succeeds with **zero passwords**.
     - `Push multi-arch Linux image to Azure Container Registry` pushes `linux/amd64` + `linux/arm64` to `<acr>.azurecr.io/user-admin:<VERSION>`.
     - `Attest ACR image SLSA build provenance` & `Attest ACR image SPDX SBOM` pass.
2. **Test `security.yml` via `workflow_dispatch` on `main`:**
   - Open GitHub **`Actions`** → **`Security & Dependency Hygiene`** → **`Run workflow`**.
   - Confirm the **`Trivy Active ACR Scan (user-admin)`** (`trivy-acr`) job logs into ACR via OIDC and scans the live `linux/amd64` & `linux/arm64` images cleanly.
3. **Verify in Azure Portal / `az` CLI:**

   ```bash
   az acr repository show-manifests --name "${ACR_NAME}" --repository user-admin --output table
   ```

   You should see the multi-arch manifest list (`amd64` + `arm64`) plus Sigstore attestations inside your ACR!

---

## 10. Common Pitfalls & Troubleshooting Cheat Sheet

| Symptom | Most Likely Cause | How to Fix It |
| :--- | :--- | :--- |
| `release-service.yml` says **`skipping ACR push and running Sigstore dry-run attestations`** | One of `secrets.AZURE_CLIENT_ID`, `secrets.AZURE_TENANT_ID`, `secrets.AZURE_SUBSCRIPTION_ID`, or `vars.AZURE_ACR_LOGIN_SERVER` is blank, OR `workflow_dispatch` was run with `publish_tagged=false`. | Check exact names under `Settings → Secrets and variables → Actions`. For manual publishes on `main`, set `publish_tagged=true` and ensure `HEAD` carries the matching `<service>/v<VERSION>` tag. |
| `Error: Invalid vars.AZURE_ACR_LOGIN_SERVER` | ACR name contains hyphens/uppercase or `https://`. | ACR names must be `5–50` lowercase alphanumeric characters only (`princesspinkacr.azurecr.io`). |
| **`AADSTS700213: No matching federated identity record found for presented assertion subject`** | The OIDC `sub` token sent by GitHub doesn't match the Federated Credential in Entra ID (almost always happens on tag pushes without an Environment!). | Read the exact `sub` reported in the error log, then either wire `environment: acr-publish` onto `release-service.yml` `publish` matching `repo:ladrost/princesspink:environment:acr-publish`, or configure a Flexible Federated Credential ([§6.10 Step 3](#step-3-add-federated-identity-credentials-the-oidc-trust-rules)). |
| `az acr login` or `docker buildx push` times out against Private ACR | ACR has `publicNetworkAccess: Disabled` while GitHub's hosted `ubuntu-latest` runner is outside your VNet. | Use a VNet-integrated / self-hosted Linux runner inside `snet-gh-runners` ([§2.3 Trap #2](#23-two-critical-traps-that-catch-beginners)). |
| `LocationNotFound` when passing `--location centralsweden` | Azure's programmatic region identifier for Sweden Central is **`swedencentral`**, not `centralsweden`. | Always pass **`--location swedencentral`** in `az`, Terraform, and Bicep ([§6.2](#62-target-azure-region-sweden-central-swedencentral--postgresql-19-availability)). |
| Logins work locally but fail with **`502` or `431 Request Header Fields Too Large`** behind Azure Front Door | `ML-DSA-65` JWTs (~4.6 KiB) exceed default 4–8 KiB proxy header buffers. | Increase header buffer size to **`>= 16 KiB`** on Azure Front Door, `snet-ingress`, and `frontend-gateway` ([§6.13](#613-edge-checklist-for-azure-front-door--16-kib-buffers--pre-launch-hold)). |
| Stage 8 `setup-verify` blocks cutover in `staging`/`prod` | `/imprint` or `/privacy` still shows bootstrap revision `1` placeholder, OR `BOOTSTRAP_ADMIN_PASSWORD` is still in Key Vault, OR `SYSTEM_ADMIN` MFA is not enrolled. | Complete all four Stage 7 steps in [`docs/SETUP.md`](SETUP.md#stage-7--operator-first-login-ceremony-legal-publishing--first-game_master-nomination) and purge `BOOTSTRAP_ADMIN_PASSWORD` from Key Vault. |
| Pushed multiple service tags with `git push --tags` and `release-service.yml` never triggered | GitHub silently drops workflow triggers when `> 3` tags are pushed at once. | Never delete published tags! Trigger `release-service.yml` via `workflow_dispatch` with `service=tagged` + `publish_tagged=true`, and always use `make tag-push` going forward. |
| Massive unexpected Azure bill from Key Vault | Accidentally provisioned single-tenant **Key Vault Managed HSM** (~$2,300–$2,400+/mo, charges even while soft-deleted) instead of **Azure Key Vault Premium** (~$15–$50/mo). | PrincessPink standardizes on **Azure Key Vault Premium** (`--sku premium`) per [`ADR-0024`](architecture/ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md) and [§3](#3-cost--billing-warnings-read-before-clicking-create)—never create a Managed HSM pool. |
