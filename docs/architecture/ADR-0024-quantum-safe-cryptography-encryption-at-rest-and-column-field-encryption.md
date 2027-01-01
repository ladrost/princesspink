# ADR-0024: Quantum-Safe Cryptography, Encryption at Rest (Data on Disk) & Column-/Field-Level Encryption Across All Schemas (PostgreSQL 19+ & SQLite)

- **Status:** Accepted *(Issue [`#128`](https://github.com/ladrost/princesspink/issues/128) / `P1-81`; Amended 2026-12-08 — Raised Minimum Go Baseline to Go `1.27.5` for Post-Quantum TLS/SumDB/FIPS Hardening [`#129`](https://github.com/ladrost/princesspink/issues/129); Amended 2027-01-01 — Standardized Cloud KMS on **Azure Key Vault Premium** [FIPS 140-3 Level 3 HSM-Backed Keys] Over Single-Tenant Managed HSM for Cost Efficiency Without Reducing Safety, & Reflected 9th Schema `economy.*` per [`ADR-0026`](ADR-0026-ingame-currency-love-pound-pricing-child-support-and-economy.md))*
- **Date:** 2026-12-05
- **Amended:** 2026-12-08, 2027-01-01
- **Deciders:** PrincessPink Architecture
- **Related Documents:** [`docs/Concept.md`](../Concept.md), [`docs/domain/data-models.md`](../domain/data-models.md), [`docs/ROADMAP.md`](../ROADMAP.md), [`docs/SETUP.md`](../SETUP.md), [`docs/DEVELOPER_GUIDE.md`](../DEVELOPER_GUIDE.md), [`SECURITY.md`](../../SECURITY.md), [`AGENTS.md`](../../AGENTS.md), [`ADR-0001`](ADR-0001-minimum-postgresql-version.md), [`ADR-0006`](ADR-0006-shared-configuration-library.md), [`ADR-0007`](ADR-0007-shared-uuid-utilities.md), [`ADR-0010`](ADR-0010-user-admin-auth-rbac-and-group-management.md), [`ADR-0011`](ADR-0011-go-as-sole-programming-language.md), [`ADR-0012`](ADR-0012-private-subnet-isolation-and-encrypted-cloud-communication.md), [`ADR-0015`](ADR-0015-scientific-access-role-and-biology-statistics-microservices.md), [`ADR-0016`](ADR-0016-technical-system-administration.md), [`ADR-0017`](ADR-0017-system-setup-and-bootstrap-process.md), [`ADR-0018`](ADR-0018-eco-modus-on-demand-microservice-activation.md), [`ADR-0022`](ADR-0022-websocket-website-ui-counterparts-and-internal-data-transfer.md), [`ADR-0023`](ADR-0023-linux-binaries-only-for-dev-test-and-prod.md), [`ADR-0025`](ADR-0025-eu-gdpr-compliance-and-user-data-subject-rights.md)

---

## Context

PrincessPink stores long-lived, privacy-sensitive, and security-critical data across **8 isolated PostgreSQL 19+ schemas** (`user_admin.*`, `website.*`, `chat.*`, `character_registry.*`, `sim_clock.*`, `gamification.*`, `stats.*`, `sysadmin.*`) and **4 SQLite persistence patterns** (per-female lifetime Egg-Reserve archives, per-ejaculation sperm-cohort artifacts, versioned read-only scientific reference curves, and optional writable `StatefulSet` WAL stores), while transmitting authentication credentials, private chats, and clinical character records across a private 14-subnet Azure AKS topology ([ADR-0012](ADR-0012-private-subnet-isolation-and-encrypted-cloud-communication.md)).

Two converging architectural realities make **immediate quantum-safe cryptographic hardening** essential right now—during early **Phase 1 (Platform Foundation)**, before `services/user-admin` or any relational/SQLite schema is created in production:

1. **The "Harvest Now, Decrypt Later" (HNDL) Quantum Threat:**
   - A future Cryptanalytically Relevant Quantum Computer (CRQC) running **Shor's algorithm** breaks classical asymmetric primitives (RSA, ECDSA, ECDH/X25519, Ed25519), while **Grover's algorithm** quadratically weakens symmetric keys and hash bounds (reducing AES-128 to ~64-bit effective security and halving hash collision/preimage margins).
   - Adversaries can capture encrypted network sessions, PostgreSQL WAL/PITR backups, NATS JetStream stream files, or Azure Blob SQLite archives today and decrypt them years later. Because PrincessPink retains multi-generational lineages, Egg-Reserve archives, user identity records, and immutable audit logs for years, deferring post-quantum hardening until Phase 5 would leave early snapshots exposed and force costly multi-terabyte column re-encryption migrations.
2. **Native Post-Quantum Cryptography in Go 1.27.5 & Defense-in-Depth Beyond Disk Encryption:**
   - PrincessPink runs on **Go 1.27.5+** (`go 1.27.5` enforced in every `go.mod`, [ADR-0011](ADR-0011-go-as-sole-programming-language.md)), whose standard library natively includes **NIST FIPS 203 (`crypto/mlkem`)**, **NIST FIPS 204 (`crypto/mldsa`, plus `crypto/x509` ML-DSA certificates)**, **RFC 9180 post-quantum hybrid HPKE (`crypto/hpke`: `MLKEM1024P384`, `MLKEM768X25519`, `MLKEM1024`)**, **`crypto/hkdf`**, **`crypto/sha3`**, and **TLS 1.3 post-quantum hybrid key exchange & ML-DSA signatures (`crypto/tls`: `SecP384r1MLKEM1024`, `X25519MLKEM768`, `SecP256r1MLKEM768`, `MLKEM1024`, `MLDSA65`, `MLDSA87`)**—all in 100% pure Go (`CGO_ENABLED=0`, preserving [ADR-0023](ADR-0023-linux-binaries-only-for-dev-test-and-prod.md) Linux static builds). Go 1.27.5 further hardens this baseline with post-quantum TLS default key-share hardening (`{X25519MLKEM768, P-384}`), `GODEBUG=tlskex`/`tlsauth` policy controls (`all` | `no256ecc` | `pq`), `cmd/go` ML-DSA SumDB verification for `sum.golang.org`, and the `lib/fips140` ML-KEM CAST fix.
   - Community **PostgreSQL 19** ([ADR-0001](ADR-0001-minimum-postgresql-version.md)) does not provide built-in cluster-wide Transparent Data Encryption (TDE), and storage-only disk encryption alone does not protect against a compromised DBA role, SQL injection/read-only backup exfiltration, cross-schema snapshot leaks, or Blob Storage exposure.

Therefore, PrincessPink must become **quantum-safe and cryptographically hardened as early as possible** across four tightly integrated layers: **Data in Transit (PQ Hybrid TLS 1.3 & ML-DSA)**, **Data at Rest on Disk (CMK Double Encryption & Encrypted SQLite VFS / NATS Disk Encryption)**, **Column-Level & Field-Level Authenticated Encryption across ALL 8 PostgreSQL 19+ schemas and ALL 4 SQLite persistence patterns**, and **shared pure-Go cryptographic plumbing (`libs/crypto`)**.

---

## Decision

PrincessPink adopts a **Four-Layer Quantum-Safe Security & Persistence Encryption Architecture** governed by a shared pure-Go platform library **`libs/crypto`** (`github.com/ladrost/princesspink/libs/crypto`), mandatory across all microservices starting in Phase 1 (implemented in Wave 1B via `P1-20` / [`#131`](https://github.com/ladrost/princesspink/issues/131) & `P1-21` / [`#132`](https://github.com/ladrost/princesspink/issues/132), completed prior to `services/user-admin` in `P1-10`).

### 1. Quantum-Safe Cryptographic Primitive Baseline (Go 1.27.5 Pure-Go Stdlib — CNSA 2.0 & NIST FIPS 203/204 Aligned)

Every cryptographic operation in PrincessPink must use quantum-resistant primitives with **at least 128-bit post-quantum security** (targeting NIST Category 3–5 / CNSA 2.0) and **zero CGo / OpenSSL runtime dependencies** ([ADR-0011](ADR-0011-go-as-sole-programming-language.md), [ADR-0023](ADR-0023-linux-binaries-only-for-dev-test-and-prod.md)):

| Security Domain | Forbidden / Deprecated | PrincessPink Quantum-Safe Standard (Go 1.27.5) | Post-Quantum Margin & Standard |
| :--- | :--- | :--- | :--- |
| **Symmetric AEAD (Columns, JSONB Fields, SQLite Pages & Blob Streams)** | AES-128, AES-CBC, unauthenticated ECB/CTR | **`AES-256-GCM`** (`crypto/aes` + `crypto/cipher`, default hardware-accelerated AES-NI/ARMv8-CE) and **`XChaCha20-Poly1305`** (`golang.org/x/crypto/chacha20poly1305`, 256-bit key, 192-bit random nonce for high-volume stateless encryption) | **≥ 128-bit PQ** against Grover (NIST SP 800-38D / CNSA 2.0) |
| **Key Derivation, Blind Indexes & Integrity Digests** | MD5, SHA-1, bare SHA-256 for long-lived anchors | **`HKDF-SHA-384` / `HKDF-SHA-512`** (`crypto/hkdf`), **`HMAC-SHA-384`** (`crypto/hmac` + `crypto/sha512`, 48-byte blind indexes & `stats.*` subject de-identification), **`SHA-384` / `SHA-512` / `SHA3-256`** (`crypto/sha512`, `crypto/sha3`) for token hashes & dataset manifests | **≥ 192-bit preimage / ≥ 128-bit PQ collision** (CNSA 2.0 minimum SHA-384) |
| **Password Hashing** | `bcrypt`, `PBKDF2-SHA1`, plaintext | **`Argon2id`** (`golang.org/x/crypto/argon2`, `m >= 64 MiB`, `t >= 3`, `p >= 2`, 16-byte CSPRNG salt, 32-byte key) **plus** column-level AEAD wrapping (`password_hash_enc`) | Memory-hard symmetric KDF resistant to Grover speedups + zero offline dump cracking |
| **Asymmetric KEK Wrapping (Envelope DEKs & Backup/SQLite Artifact Keys)** | Classical RSA-OAEP or ECDH alone | **Hybrid Post-Quantum HPKE** via Go 1.27.5 stdlib **`crypto/hpke`**: **`hpke.MLKEM1024P384()` + `hpke.HKDFSHA384()` + `hpke.AES256GCM()`** (wrapping 256-bit DEKs with `crypto/mlkem` FIPS 203 ML-KEM-1024 + P-384 hybrid KEM, backed by **Azure Key Vault Premium** [FIPS 140-3 Level 3 HSM-backed keys & CSI secrets] in cloud) | **NIST Category 5** (FIPS 203 ML-KEM-1024) + classical P-384 hybrid defense-in-depth |
| **Digital Signatures (Access JWTs, Internal X.509 mTLS PKI, SQLite Reference Manifests)** | RSA, ECDSA-P256, Ed25519-only long-term roots | **FIPS 204 ML-DSA** via Go 1.27.5 stdlib **`crypto/mldsa`** & **`crypto/x509`**: **`ML-DSA-65`** (`mldsa.MLDSA65()`, TLS `tls.MLDSA65`) default for access JWTs (`alg: ML-DSA-65`), internal mTLS workload certificates, and read-only scientific SQLite dataset signatures; **`ML-DSA-87`** (`mldsa.MLDSA87()`) for internal root/intermediate CAs. *(Transitional `EdDSA` / Ed25519 `kid` coexistence is supported in `GetJWKS` strictly for external/browser tooling compatibility while internal edge defaults to `ML-DSA-65`.)* | **NIST Category 3–5** (FIPS 204 ML-DSA-65 / ML-DSA-87, RFC 9881) + crypto-agile `alg`/`kid` rotation |
| **TLS 1.3 / mTLS Key Exchange (Data in Transit)** | TLS ≤ 1.2, classical-only `X25519` / `P-256` without PQ KEM in cloud | **Mandatory Post-Quantum Hybrid TLS 1.3** in `libs/config` (`TLS_PQ_REQUIRED=true` in `dev`/`staging`/`prod`): explicit `tls.Config.CurvePreferences` prioritizing **`tls.SecP384r1MLKEM1024`**, **`tls.X25519MLKEM768`**, **`tls.SecP256r1MLKEM768`**, and optional pure **`tls.MLKEM1024`** (Go 1.27+) for internal AKS mTLS; fail-fast startup error if classical-only fallback is configured in cloud | Eliminates HNDL wiretap risk across all 14 subnets (`ADR-0012`) |
| **Opaque Security Tokens & Peppers** | 128-bit tokens, UUIDv7 as secrets | `crypto/rand` **≥ 256-bit (32 bytes)** for opaque session/reset/invite tokens (hashed via **SHA-384**); **≥ 384-bit (48 bytes)** for `STATS_HMAC_PEPPER` and blind-index master keys | **≥ 128–192-bit PQ** entropy margin |

---

### 2. Layer 1 — Encryption at Rest (Data on Disk) Across All Storage Tiers

Every persistent disk, backup, stream log, and object container holding PrincessPink data must be encrypted on disk at the infrastructure/storage layer:

1. **Azure Database for PostgreSQL 19+ Flexible Server (`snet-postgresql`):**
   - Enforce **Double Encryption at Rest**: Azure Storage Infrastructure Encryption (FIPS 140-3 AES-256) layered underneath **Customer-Managed Keys (CMK)** stored as HSM-backed keys (`RSA-HSM`) in **Azure Key Vault Premium** (FIPS 140-3 Level 3, Azure RBAC, Private Endpoint only, soft-delete `>= 90 days` + purge-protection mandatory), covering primary data files, WAL segments, temporary sort/spill files, read replicas, and geo-redundant immutable PITR backups.
   - Enable **PostgreSQL `initdb --data-checksums`** (default in PG 19) for silent bit-rot detection, and optionally enable **Azure Confidential Computing (Confidential VMs with AMD SEV-SNP / Intel TDX TEEs)** where regionally supported (standard `swedencentral` launch baseline uses Intel `Standard_D4ds_v5` + Premium SSD v2 per [`docs/PHASE5_AZURE_GITHUB_CHECKLIST.md` §6.3](../PHASE5_AZURE_GITHUB_CHECKLIST.md#63-azure-database-for-postgresql-19-flexible-server-instance-sizing--benchmarks)).
2. **AKS Node Disks, Writable PVCs & Ephemeral Storage (`snet-*`):**
   - All AKS node OS disks, **Ephemeral OS Disks** (including Eco Modus `DEEP_ECO` `minCount = 0` pools, [ADR-0018](ADR-0018-eco-modus-on-demand-microservice-activation.md)), and Azure Managed Disk PVCs (e.g., writable simulation SQLite `StatefulSet` shards) mandate **Encryption at Host** + **CMK Disk Encryption Sets (DES)** backed by **Azure Key Vault Premium** (FIPS 140-3 Level 3 HSM-backed keys).
   - Ephemeral per-ejaculation SQLite build scratch directories mount RAM-backed `emptyDir: { medium: Memory }` (`tmpfs`, Kubernetes node swap disabled) so transient gamete working sets never touch unencrypted disk blocks.
3. **NATS JetStream Persistent Stream Storage (`snet-messaging`):**
   - NATS JetStream file stores reside on CMK-encrypted Azure Managed Disks **and** enable **JetStream native encryption at rest** (`jetstream { cipher: aes ... }` with a 256-bit key loaded from Key Vault CSI `*_FILE`) so durable events (`USERS_GOVERNANCE`, `CHAT_*`, `SIMULATION_LIFECYCLE`, etc.) buffered while Eco Modus tiers sleep remain doubly encrypted on disk.
4. **Azure Blob Storage (`egg-reserves` & `ejaculation-cohorts`) & ACR (`snet-private-endpoints`):**
   - Enforce Storage Account **Double Infrastructure Encryption** + **CMK (Azure Key Vault Premium `RSA-HSM`)** + `secureTransferRequired = true` (TLS 1.3), **combined with client-side chunked AEAD encryption (`ppenc-stream1`) before upload** (see §5 below) so Blob Storage never observes plaintext SQLite bytes.
   - Azure Container Registry (`ACR`) enables CMK encryption at rest and OCI artifact signing.
5. **Local Linux Development (`ENVIRONMENT=local`):**
   - Contributors are advised to run Docker volumes on encrypted Linux filesystems (`LUKS2` / `dm-crypt` AES-256-XTS or encrypted ZFS), while **Layer 2–4 application column-/field-level encryption and encrypted SQLite VFS/streams remain active by default locally** using synthetic `.local/secrets/` KEKs (`0600`) generated by `make setup-local` ([ADR-0017](ADR-0017-system-setup-and-bootstrap-process.md))—guaranteeing 100% local-to-cloud cryptographic parity.

---

### 3. Layer 2 — Shared `libs/crypto` Module, Per-Context Key Hierarchy & `ppenc1` Envelope

To enforce uniform cryptographic correctness, zero copy-paste crypto bugs, and strict bounded-context isolation across 35+ microservices, PrincessPink introduces a **6th shared platform library: `libs/crypto`** (`github.com/ladrost/princesspink/libs/crypto`, pure Go 1.27.5, zero domain logic, compulsory `ADR-0014` `doc.go`, `README.md`, and runnable `Example*` tests).

#### 3.1 Strict Per-Bounded-Context Key Isolation (Zero Blast Radius Across Schemas)

Each of the 8 PostgreSQL 19+ schemas and the SQLite gamete store receives its **own independent Root KEK** mounted strictly inside its owning namespace/private subnet via Azure Key Vault CSI `*_FILE` (or `.local/secrets/` locally):

```text
Azure Key Vault Premium (FIPS 140-3 Level 3 HSM-Backed CMKs & Isolated Root KEKs — strictly 1 per Bounded Context, never shared)
  ├── kek-user-admin          (mounted ONLY in snet-user-admin)
  ├── kek-website             (mounted ONLY in snet-website)
  ├── kek-chat                (mounted ONLY in snet-chat)
  ├── kek-character-registry  (mounted ONLY in snet-character-sheet: character-registry ONLY)
  ├── kek-economy             (mounted ONLY in snet-character-sheet: economy-service ONLY — ADR-0026)
  ├── kek-sim-clock           (mounted ONLY in snet-simulation: sim-clock ONLY)
  ├── kek-gamification        (mounted ONLY in snet-character-sheet: gamification-service ONLY)
  ├── kek-stats               (mounted ONLY in snet-statistics: stats-ingestor & stats-aggregator)
  ├── kek-sysadmin            (mounted ONLY in snet-sysadmin: sysadmin-service ONLY)
  └── kek-sqlite-gametes      (mounted ONLY in snet-simulation gamete workers & character-registry wrap API)
          │
          ▼  Hybrid PQ Envelope Wrap: hpke.MLKEM1024P384() + HKDF-SHA-384 + AES-256-GCM (or Key Vault Premium HSM WrapKey)
  Schema / Artifact DEK Ring (<schema>.encryption_keys — Level 0 root table, 0 FKs, REVOKE DELETE)
    • key_version SMALLINT PK, dek_id UUID, wrap_alg, wrapped_dek BYTEA, aead_alg, status (ACTIVE|DECRYPT_ONLY|RETIRED)
          │
          ▼  HKDF-SHA-384 Purpose-Separated Subkeys (crypto/hkdf, never reuse keys across domains)
    ├── subkey_enc  = HKDF-SHA-384(DEK, salt=key_version, info="princesspink:v1:enc:<schema>:<table>:<column>")
    ├── subkey_bidx = HKDF-SHA-384(DEK_BIDX, salt=key_version, info="princesspink:v1:bidx:<schema>:<table>:<column>")
    └── subkey_chan = HKDF-SHA-384(DEK, salt=key_version, info="princesspink:v1:enc:chat:messages:body_enc|<channel_id>")
```

*(Note: `frontend-*`, `sheet-aggregator`, `attr-*`, `portrait-renderer`, and `eco-orchestrator` hold **zero** database encryption KEKs/DEKs; `sysadmin-service` holds strictly `kek-sysadmin` and is explicitly denied access to all gameplay, chat, and PII KEKs per [ADR-0016](ADR-0016-technical-system-administration.md).)*

#### 3.2 Self-Describing Binary Ciphertext Envelope (`ppenc1`) & Mandatory AAD Binding

Every encrypted PostgreSQL `BYTEA` column, encrypted SQLite `BLOB` column, and encrypted JSONB field uses the canonical, crypto-agile **`ppenc1`** binary wire format:

```text
+------------+------------+------------+---------------+----------------------+-------------------+---------------+
| magic (2B) | ver (1B)   | alg (1B)   | key_ver (2B)  | nonce (12B or 24B)   | ciphertext (N B)  | auth tag (16B)|
| 0x50 0x50  | 0x01       | 0x01=GCM   | uint16 BE     | CSPRNG per encrypt   | AEAD payload      | GCM/Poly1305  |
| ("PP")     |            | 0x02=XCha  |               |                      |                   |               |
+------------+------------+------------+---------------+----------------------+-------------------+---------------+
```

- **Mandatory Associated Data (AAD) — Anti-Swap Tamper Protection:**
  Every `Seal(ctx, keyRef, aad, plaintext)` and `Open(ctx, keyRef, aad, ciphertext)` call **must** supply canonical structured AAD binding the ciphertext permanently to its exact table, column, row primary key, key version, and (for JSONB fields) JSON pointer path:
  - **Column AAD:** `"<schema>.<table>.<column>|<row_pk_uuid>|<key_version>"`
  - **Field-Level JSONB AAD:** `"<schema>.<table>.<column>|<row_pk_uuid>|<json_pointer_path>|<key_version>"`
  - **SQLite Cell AAD:** `"sqlite.<artifact_kind>.<table>.<column>|<entity_uuid>|<cell_id>|<key_version>"`
  Any attempt to transplant an encrypted column or field between rows, columns, tables, or characters fails AEAD authentication immediately (`crypto.ErrCiphertextTampered`).
- **Field-Level JSONB Representation (`{"_ppenc": "<base64url-no-pad(ppenc1)>"}`):**
  When a `JSONB` column must preserve non-sensitive structural keys for PostgreSQL 19 SQL/JSON `CHECK` constraints or operational queries (e.g., `user_admin.groups.simulation_config`, `website.page_revisions.showcase_config`), sensitive nested values are encrypted individually via `libs/crypto.SealJSONField` / `OpenJSONField` using a reserved sentinel object `{"_ppenc": "<base64url>"}` with the exact JSON Pointer path (`$.gm_private_notes`, `$.contact_email`, etc.) bound into AAD.
- **Exact-Match Blind Indexes (`HMAC-SHA-384`):**
  Where an encrypted column requires `UNIQUE` enforcement or $O(\log N)$ equality queries without exposing plaintext to PostgreSQL logs, `pg_stat_statements`, query plans, or DBAs (for example `user_admin.users.email` or `gamification.gm_campaign_presets.name`), the schema stores:
  - `<col>_enc BYTEA NOT NULL` — randomized `ppenc1` AEAD ciphertext (never deterministic).
  - `<col>_bidx BYTEA NOT NULL` — deterministic 48-byte `HMAC-SHA-384(subkey_bidx, canonical_normalized_plaintext)` paired with `bidx_key_version SMALLINT NOT NULL DEFAULT 1` for zero-downtime blind-index rotation.
  - Plaintext values are **never** stored on disk or passed in unparameterized SQL.

#### 3.3 Four-Tier Column & Field Encryption Classification Law

Every column and JSONB field across all 8 PostgreSQL 19+ schemas and 4 SQLite persistence patterns must be classified explicitly in SQL migrations (`COMMENT ON COLUMN`):

| Tier | Classification | Storage Representation | Use Cases |
| :---: | :--- | :--- | :--- |
| **Tier 0** | `TIER_0_PUBLIC_STRUCTURAL` | Native PostgreSQL/SQLite typed column (protected by Layer 1 CMK Disk Encryption) | `uuidv7()` PKs/FKs, timestamps, closed `CHECK` enums, bounded numeric clinical/simulation metrics needed for `CHECK`/GiST/OLAP queries (`fertility_score`, `desire_points_*`, `k_threshold`, `clock_state`). |
| **Tier 1** | `TIER_1_BLIND_INDEXED` | `<col>_enc BYTEA` (`ppenc1`) + `<col>_bidx BYTEA` (`HMAC-SHA-384`) + `bidx_key_version SMALLINT` | Equality-searchable unique sensitive identifiers (`user_admin.users.email`, `gamification.gm_campaign_presets.name`). |
| **Tier 2** | `TIER_2_COLUMN_ENCRYPTED` | `<col>_enc BYTEA` / `BLOB` (`ppenc1` with row+column AAD) | All PII, auth secrets, private messages, character names, diploid/haploid DNA, genetic risk scores, PRNG seeds, free-text rationales, immutable history deltas, audit payloads, outbox payloads, and SysAdmin execution params/results. |
| **Tier 3** | `TIER_3_FIELD_ENCRYPTED_JSONB` | `JSONB` with sensitive sub-fields wrapped in `{"_ppenc": "<base64url(ppenc1)>"}` (JSON-pointer AAD) | Structured configs retaining queryable/validated non-sensitive keys (`groups.simulation_config`, `page_revisions.showcase_config`, `eco_mode_policies.tier_overrides`). |

---

### 4. Layer 3 — Authoritative Column-Level & Field-Level Encryption Coverage Across All 8 PostgreSQL 19+ Schemas

Complete DDL definitions live in [`docs/domain/data-models.md` §5](../domain/data-models.md#5-authoritative-postgresql-19-schemas-by-bounded-context). Every bounded context adds a Level 0 root `<schema>.encryption_keys` table (`REVOKE DELETE`, zero FKs, storing strictly KEK-wrapped DEKs) and encrypts every sensitive column/field as summarized below:

| Bounded Context & Schema | Isolated Root KEK (`*_FILE`) | Tier 1 Blind-Indexed (`*_enc` + `*_bidx`) | Tier 2 Column-Encrypted (`*_enc BYTEA`) | Tier 3 Field-Encrypted `JSONB` & Hash Upgrades |
| :--- | :--- | :--- | :--- | :--- |
| **1. `user_admin.*`** | `USER_ADMIN_KEK_FILE` (+ per-user `user_erasure_keys` crypto-shredding per [ADR-0025](ADR-0025-eu-gdpr-compliance-and-user-data-subject-rights.md)) | `users.email_enc` + `email_bidx` (`UNIQUE`, randomized on Art. 17 erasure), `email_change_tokens.{new_email_enc, new_email_bidx}` | Per-user `user_pii_dek`: `users.{email_enc, display_name_enc}`, `sessions.ip_prefix_enc`, `gm_promotion_requests.request_note_enc`, `email_change_tokens.new_email_enc`, `gdpr_requests.user_statement_enc`, `gdpr_export_artifacts.payload_enc`; Schema DEK: `users.password_hash_enc`, `mfa_credentials.{encrypted_secret, public_key_enc}`, `gm_promotion_requests.decision_reason_enc`, `gdpr_requests.resolution_reason_enc`, `user_bans.{reason_enc, lift_reason_enc}`, `groups.name_enc`, zero-PII `audit_logs.{old_state_enc, new_state_enc, metadata_enc}`, `outbox_events.payload_enc` | `groups.simulation_config` & `eco_mode_policies.tier_overrides` (`_ppenc` sensitive sub-fields); all opaque token hashes (`sessions`, `email_verification_tokens`, `email_change_tokens`, `password_reset_tokens`, `group_invitations`) & `user_agent_hash` upgraded to **SHA-384 / HMAC-SHA-384** (48 bytes); satisfies GDPR Art. 32 & Art. 34(3)(a). |
| **2. `website.*`** | `WEBSITE_KEK_FILE` | — *(routing `slug` + `locale` remain Tier 0 for `PUBLIC` `CHECK`)* | `page_revisions.{content_markdown_enc, rendered_html_enc, change_summary_enc}`, `service_result_snapshots.payload_enc`, `outbox_events.payload_enc` | `page_revisions.showcase_config` (`PUBLIC` empty-object trigger preserved; authenticated widget secrets/metadata field-encrypted via `_ppenc`); digests upgraded to `content_sha384`. |
| **3. `chat.*`** | `CHAT_KEK_FILE` | — | `channels.custom_name_enc`, `messages.body_enc` *(per-channel HKDF-SHA-384 subkey + `body_char_len` CHECK 1..2000)*, `moderation_logs.reason_enc`, `outbox_events.payload_enc` | Structural channel keys (`world_server_id`, `group_id`, `dm_user_low_id`/`high_id`) remain Tier 0 for `UNIQUE`/ACL enforcement. |
| **4. `character_registry.*`** | `CHARACTER_REGISTRY_KEK_FILE` | — | `characters.name_enc`, `character_genomes.{diploid_dna_enc, genetic_risk_markers_enc}`, `character_generation_records.{generation_params_enc, prng_seed_enc}`, `character_health_profiles.rp_lifestyle_profile_enc`, `character_male_reproductive_profiles.visual_preferences_enc` *(seals immutable `ADR-0021` preference traits)*, `character_breast_profiles.breast_cancer_genetic_risk_enc`, `character_egg_reserves.artifact_dek_wrapped`, `ejaculation_records.artifact_dek_wrapped`, `character_transfers.{offer_note_enc, reversal_reason_enc}`, `weight_adjustments.reason_enc`, `health_adjustments.reason_enc`, `lifecycle_events.payload_enc`, `roleplay_events.{event_params_enc, roll_outcome_enc, reason_enc, prng_seed_enc}`, `simulation_runs.prng_seed_enc`, `character_attribute_history.{previous_value_enc, new_value_enc}`, `outbox_events.payload_enc` | Preserves all `CHECK`, GiST non-overlap, `PRE_PUBERTAL` child-safety, `REPLAY_IMMUTABLE`, and PG 19 `WITH RECURSIVE ... CYCLE` / SQL/PGQ lineage indexes while hiding names, genomes, hereditary cancer risks, seeds, rationales, and every historical delta on disk. |
| **5. `sim_clock.*`** | `SIM_CLOCK_KEK_FILE` | — | `clock_state_transitions.reason_enc`, `outbox_events.payload_enc` | Operational clock state (`sim_start_date`, `current_sim_time`, `clock_state`, rate) remains Tier 0 (CMK disk-encrypted) for Eco Modus `running_group_clocks_count`. |
| **6. `gamification.*`** | `GAMIFICATION_KEK_FILE` | `gm_campaign_presets.name_enc` + `name_bidx` (`UNIQUE (owner_gm_user_id, name_bidx)`) | `player_class_profiles.{dynasty_house_crest_enc, dynasty_house_motto_enc}` *(+ `motto_char_len <= 120`)*, `gm_campaign_presets.{description_enc, simulation_config_enc}`, `genetic_codex_entries.metadata_enc`, `group_challenges.{target_config_enc, progress_state_enc}`, `dynasty_almanacs.{title_enc, almanac_payload_enc}`, `outbox_events.payload_enc` | Preserves `v_player_class_summary` view, `xp_ledger` immutability, `xp_daily_caps`, and `community_visibility` opt-in index. |
| **7. `stats.*`** | `STATS_KEK_FILE` + `STATS_HMAC_PEPPER_FILE` *(≥384-bit)* | — | `computed_snapshots.payload_enc` *(+ `content_sha384`)*, `export_audits.filter_details_enc`, `outbox_events.payload_enc` | `cohort_subjects.subject_hash` upgraded to **keyed `HMAC-SHA-384`** (48-byte PQ-resistant de-identification); `filter_fingerprint` upgraded to **SHA-384**; de-identified analytical fact columns remain Tier 0 (CMK disk-encrypted) for fast SQL biostatistics with `k >= 10` enforcement. |
| **8. `sysadmin.*`** | `SYSADMIN_KEK_FILE` | — | `action_executions.{parameters_enc, rationale_enc, result_summary_enc}`, `outbox_events.payload_enc` | Governance constraints (`risk_tier`, `mfa_step_up_verified_at <= 300s`, `approved_by != requested_by`, terminal-state seal trigger) remain Tier 0 DB-enforced. |

---

### 5. Layer 4 — Pure-Go SQLite Encryption at Rest (Disk & Blob) & Column-Level Encryption Across All 4 SQLite Patterns (`CGO_ENABLED=0`)

PrincessPink forbids introducing CGo/SQLCipher (`CGO_ENABLED=1`) because it breaks static Linux `distroless/static` builds ([ADR-0011](ADR-0011-go-as-sole-programming-language.md), [ADR-0023](ADR-0023-linux-binaries-only-for-dev-test-and-prod.md)). Instead, `libs/crypto` delivers **100% pure-Go encryption at rest and column-level encryption** seamlessly on top of `modernc.org/sqlite`:

1. **Per-Artifact Unique 256-Bit DEKs Wrapped with Hybrid ML-KEM-1024 (`hpke.MLKEM1024P384`):**
   - Every per-female Egg-Reserve (`egg_reserve_<character_uuid>.sqlite.enc`) and every per-ejaculation Sperm-Cohort (`ejaculation_<event_uuid>.sqlite.enc`) generates its own unique 256-bit `artifact_dek` wrapped with `kek-sqlite-gametes` via `hpke.MLKEM1024P384() + HKDF-SHA-384 + AES-256-GCM` and persisted in `character_registry.{character_egg_reserves,ejaculation_records}.artifact_dek_wrapped`.
   - **Instant Crypto-Shredding:** Retiring an expired TTL ejaculation cohort simply destroys its `artifact_dek_wrapped` alongside Blob deletion—rendering any transient replicas or backup snapshots mathematically unrecoverable immediately.
2. **Data-on-Disk Encryption via Pure-Go `modernc.org/sqlite/vfs` (`libs/crypto/sqlitevfs`) & Chunked Blob AEAD (`ppenc-stream1`):**
   - **On Local Disk / PVC (Active SQLite & WAL Files):** `libs/crypto/sqlitevfs` registers a pure-Go custom SQLite VFS via `modernc.org/sqlite/vfs.Register` that encrypts every 4 KiB SQLite database page and WAL frame on disk using `AES-256-GCM` with HKDF-SHA-384 per-page subkeys, page-index AAD, and random per-write nonces stored in SQLite's native reserved page bytes (`PRAGMA reserve_bytes = 28`: 12B nonce + 16B GCM tag)—ensuring **zero plaintext SQLite or WAL pages ever hit disk** while staying 100% `CGO_ENABLED=0`!
   - **On Azure Blob Storage (`egg-reserves`, `ejaculation-cohorts`):** Artifacts are additionally sealed into authenticated **chunked AEAD streams (`ppenc-stream1`)** (64 KiB chunks, per-chunk random nonce, chunk-index + final-chunk-flag AAD preventing chunk reordering, splicing, or truncation) on top of Azure Blob Storage CMK Double Encryption. Eco Modus `SIGTERM` drains execute `PRAGMA wal_checkpoint(TRUNCATE);`, close handles, stream-seal to Blob, and release leases ([ADR-0018](ADR-0018-eco-modus-on-demand-microservice-activation.md)).
3. **Column-Level Encryption Inside Gamete SQLite Schemas:**
   - Inside `egg_reserve_<character_uuid>.sqlite`: `egg_reserve_meta.prng_seed_enc`, `egg_cells.haploid_dna_enc`, and `egg_cells.surface_profile_enc` (`BLOB NOT NULL`, `ppenc1` with `(character_uuid, cell_id)` AAD). Indexed selection columns (`cell_id`, `status`, `quality_score`, `atresia_risk`) remain native SQLite columns (protected on disk by `sqlitevfs` + `ppenc-stream1`).
   - Inside `ejaculation_<event_uuid>.sqlite`: `ejaculation_meta.prng_seed_enc`, `sperm_cells.haploid_dna_enc`, and `sperm_cells.surface_profile_enc` (`BLOB NOT NULL`, `ppenc1` with `(ejaculation_id, cell_id)` AAD). Indexed race columns (`cell_id`, `sex_chromosome`, `motility_score`, `morphology_score`, `viability_score`, `status`) remain native SQLite columns (protected on disk by `sqlitevfs` + `tmpfs` + `ppenc-stream1`).
4. **Read-Only Scientific Reference SQLite Datasets (`*_curves.sqlite`):**
   - Contain zero PII or player data; protected on disk by Layer 1 Azure Managed/Ephemeral OS Disk & ACR CMK Encryption at Rest (with optional `ppenc-stream1` confidentiality bundle for operator-private calibrations).
   - **Quantum-Safe Authenticity:** Every reference dataset embeds `content_sha384 TEXT NOT NULL`, `signature_mldsa65 BLOB NOT NULL`, and `signing_key_id TEXT NOT NULL` inside `dataset_metadata`—signed at build time with **FIPS 204 `ML-DSA-65`** (`crypto/mldsa`) and verified fail-fast on pod startup and Stage 4 `setup-verify` ([ADR-0017](ADR-0017-system-setup-and-bootstrap-process.md)).
5. **Optional Writable Ephemeral Simulation SQLite (`StatefulSet` PVC WAL):**
   - Must run on CMK-encrypted Azure Managed Disk PVCs **and** open exclusively through `libs/crypto/sqlitevfs` with column-level `*_enc BLOB` encryption on any cached character/genome/seed data.

---

### 6. Zero-Downtime Key Rotation, PostgreSQL 19 `REPACK (CONCURRENTLY)` & Crypto-Agility

1. **Multi-Version Key Ring (`ACTIVE` → `DECRYPT_ONLY` → `RETIRED`):**
   - Rotating any schema DEK inserts `key_version = N+1` (`ACTIVE`) into `<schema>.encryption_keys` and demotes `N` to `DECRYPT_ONLY`. Services immediately encrypt new writes with `N+1` while seamlessly decrypting older rows via the `key_version` embedded in each `ppenc1` header.
   - An audited `sysadmin-service` (`ADR-0016`) or maintenance batch job re-encrypts remaining `key_version = N` rows in bounded batches (respecting `REVOKE UPDATE` on append-only tables by using a dedicated audited re-key procedure or maintaining `DECRYPT_ONLY` key archival for immutable ledgers like `audit_logs` and `character_attribute_history`—never breaking `REPLAY_IMMUTABLE` audit hashes!).
   - On mutable tables (e.g., `users`, `sessions`, `characters`, `messages`), PostgreSQL 19's **`REPACK (CONCURRENTLY)`** ([ADR-0001](ADR-0001-minimum-postgresql-version.md)) reclaims dead tuples left by online re-encryption with **zero table locks**.
2. **Key Vault Premium KEK Rotation:** Rotating a root KEK re-wraps only the tiny rows in `<schema>.encryption_keys` (and `artifact_dek_wrapped` pointers) using `hpke.MLKEM1024P384()`—completing in milliseconds without rewriting table data!
3. **JWT & mTLS PKI Crypto-Agility:** `user-admin.GetJWKS` publishes overlapping `kid` entries supporting **`ML-DSA-65`** (primary) and transitional **`EdDSA`** (`>= 2×` access-JWT TTL overlap). Internal AKS mTLS (`cert-manager` + `libs/config`) enforces hybrid PQ TLS 1.3 key exchange immediately and migrates leaf/CA X.509 certificates to native Go 1.27 `ML-DSA-65`/`ML-DSA-87` (`crypto/x509` RFC 9881) without breaking service APIs.

---

## Options Considered

| Option | Description | Evaluation |
| :--- | :--- | :--- |
| **1. Four-Layer Pure-Go Quantum-Safe Defense-in-Depth (`libs/crypto` + CMK Disk + PG 19 Column/Field AEAD + Pure-Go SQLite VFS/Stream + Go 1.27.5 PQ TLS/ML-DSA)** | Combines Azure CMK Double Encryption at Rest, shared pure-Go `libs/crypto` (`AES-256-GCM`/`XChaCha20-Poly1305`, `HKDF-SHA-384`, `HMAC-SHA-384` blind indexes, `hpke.MLKEM1024P384()`, `crypto/mldsa`), per-context KEKs, `modernc.org/sqlite/vfs` encrypted pages, and Go 1.27.5 PQ Hybrid TLS 1.3. | **Selected.** Zero CGo (`CGO_ENABLED=0`), zero non-Go dependencies (`ADR-0011`), protects against both disk theft and DBA/SQL-dump/HNDL quantum adversaries, keeps `CHECK`/GiST/OLAP queries fast, and integrates cleanly before `user-admin` ships in Phase 1. |
| **2. Disk/Storage Encryption Only (Azure Managed Disk + Flexible Server CMK Without Column/Field Encryption)** | Rely solely on cloud storage-level AES-256 encryption and TLS 1.3. | **Rejected.** Leaves plaintext PII, chat messages, genomes, PRNG seeds, and audit payloads exposed to database dumps, compromised DB roles, misconfigured backups, and cross-service snapshot leaks; fails the explicit column-level and field-level encryption mandate. |
| **3. PostgreSQL `pgcrypto` Server-Side Encryption or Third-Party PostgreSQL Fork (`pg_tde`)** | Encrypt inside PostgreSQL via `pgcrypto` SQL calls or deploy Percona Server for PostgreSQL with `pg_tde`. | **Rejected.** `pgcrypto` passes plaintext and keys across the DB boundary into PostgreSQL memory/logs (`pg_stat_statements`) and cannot bind application-level AAD cleanly; Percona `pg_tde` is unsupported on managed Azure Database for PostgreSQL Flexible Server and ties upgrades to fork-specific tooling (`pg_tde_upgrade`). |
| **4. CGo SQLCipher (`CGO_ENABLED=1` + OpenSSL) for SQLite** | Compile C SQLCipher linked with OpenSSL into simulation microservices. | **Rejected.** Violates PrincessPink's `CGO_ENABLED=0` static Linux `distroless/static` container posture ([ADR-0008](ADR-0008-multi-module-makefile-build-automation.md), [ADR-0023](ADR-0023-linux-binaries-only-for-dev-test-and-prod.md)), reintroduces C/OpenSSL CVE surface into `Trivy` scans, and complicates `linux/amd64` + `linux/arm64` cross-compilation. |
| **5. Deferring Post-Quantum Cryptography Until Phase 5** | Build Phase 1–4 with classical-only Ed25519, classical TLS, and unencrypted columns, then retrofit later. | **Rejected.** Retrofitting `email_enc`+`email_bidx`, `body_enc`, `diploid_dna_enc`, and `character_attribute_history` across millions of rows and append-only ledgers after Phase 1–4 creates massive schema churn and leaves early backups vulnerable to HNDL attacks. |
| **6. Single-Tenant Azure Key Vault Managed HSM (~$2,300–$2,400+/mo) vs. Azure Key Vault Premium (~$15–$50/mo) *(2027-01-01 Amendment)*** | Provision dedicated single-tenant Managed HSM pools across `dev`/`staging`/`prod` instead of Azure Key Vault Premium with FIPS 140-3 Level 3 HSM-backed keys. | **Managed HSM Rejected for Cost Efficiency; Azure Key Vault Premium Selected.** Azure Key Vault Premium provides identical **FIPS 140-3 Level 3** hardware-backed `RSA-HSM` CMKs for PostgreSQL 19+, AKS Disk Encryption Sets, ACR, and Blob Storage plus CSI-mounted `*_FILE` secrets and certificates in one private-endpoint vault—saving **>$27,000/yr per environment** with zero loss in four-layer quantum-safe safety (`hpke.MLKEM1024P384()`, `ppenc1` AEAD, `ML-DSA-65`, PQ Hybrid TLS 1.3). Single-tenant Managed HSM remains an optional drop-in upgrade only if future external regulatory compliance requires dedicated single-tenant HSM partitions. |

---

## Rationale & Alignment with PrincessPink Requirements

1. **Zero Rework by Landing Before `services/user-admin` (`P1-10`):** Implementing `libs/crypto` (`P1-20` / [`#131`](https://github.com/ladrost/princesspink/issues/131)) and hardening `libs/config`/`grpcutil`/`telemetry` (`P1-21` / [`#132`](https://github.com/ladrost/princesspink/issues/132)) in Wave 1B (complete & signed off) ensures `services/user-admin` (`P1-10`–`P1-16`) and every Phase 2–5 microservice ships with quantum-safe encryption from its very first migration and PR.
2. **100% Pure-Go & Linux-Only Static Binaries (`ADR-0011`, `ADR-0023`):** Every primitive (`crypto/mlkem`, `crypto/mldsa`, `crypto/hpke`, `crypto/hkdf`, `crypto/tls`, `crypto/aes`, `crypto/sha512`, `crypto/sha3`, `modernc.org/sqlite/vfs`) compiles statically with `GOOS=linux CGO_ENABLED=0` onto `distroless/static`.
3. **Preserves Every Domain, Privacy & Eco Modus Invariant:**
   - **≥3NF & Acyclic Graphs:** Adding `<schema>.encryption_keys` (Level 0 root, zero FKs) introduces zero foreign-key cycles and zero normalization anomalies.
   - **Performance & Queryability:** Keeping Tier 0 structural keys/enums/metrics native lets PostgreSQL 19 B-tree skip scans, GiST pregnancy non-overlap exclusions, `WITH RECURSIVE ... CYCLE` / SQL/PGQ lineage queries, and `stats.*` biostatistics execute at full speed while protecting every sensitive field.
   - **Eco Modus Compatibility (`ADR-0018`):** Key loading happens once at `< 200 ms` startup from mounted `*_FILE` paths (or Key Vault Premium HSM unwrap with in-memory DEK caching), adding `< 0.1 ms` per column operation and zero background daemons.
   - **Zero PII in Logs/Metrics/JWTs (`ADR-0003`, `ADR-0004`):** `libs/crypto` never logs keys, nonces, or plaintexts; `libs/config.Secret` wraps all key material as `"[REDACTED]"`.

---

## Consequences

### Positive
- Hardens PrincessPink end-to-end against both classical threats (disk theft, backup exfiltration, DBA snooping, row/column ciphertext swapping, supply-chain curve tampering) and future quantum threats (**HNDL**, Shor's algorithm, Grover's algorithm) from Phase 1 onward.
- Eliminates cryptographic duplication across 35+ microservices via one audited, tested `libs/crypto` module.
- Enables instant crypto-shredding for TTL-expired per-ejaculation SQLite artifacts and strict per-schema blast-radius containment.

### Trade-offs & Operational Notes
- **No SQL `LIKE` / Substring Search on Encrypted Columns:** Columns in Tier 1 (`email_enc` + `email_bidx`) support exact-match lookup only; columns in Tier 2 (`display_name_enc`, `messages.body_enc`, `characters.name_enc`) cannot be searched via SQL `ILIKE` on the database server. Exact lookups use `*_bidx`; UI filtering operates over bounded authorized sets decrypted in memory inside the owning microservice (`user-admin`, `character-registry`, `chat-service`).
- **Larger Signature & Key-Exchange Sizes (ML-DSA-65 / ML-KEM-1024):** An `ML-DSA-65` signature is ~3,309 bytes (vs. 64 bytes for Ed25519), making an `ML-DSA-65` access JWT ~4.6 KiB. HTTP proxies (`Azure Front Door`, `snet-ingress`, `frontend-gateway`) and cookie/header buffers must explicitly configure header limits (`>= 16 KiB`)—and because refresh tokens remain compact 256-bit opaque cookies while access JWTs are verified in-memory via cached `GetJWKS`, overhead remains well within sub-millisecond edge budgets.
- **Immutable Ledger Re-Key Discipline:** Append-only tables with `REVOKE UPDATE, DELETE` (`audit_logs`, `character_attribute_history`, `xp_ledger`) retain prior `DECRYPT_ONLY` DEKs in `<schema>.encryption_keys` (re-wrapping only the tiny DEK rows when rotating the root KEK!) rather than mutating sealed historical records.
- **Key Backup & Recovery Rigor:** Losing a Bounded Context's Key Vault Premium KEK or CMK permanently renders its Tier 1–3 columns and SQLite gamete artifacts unrecoverable. Phase 5 IaC & Stage 2 Setup ([`docs/SETUP.md`](../SETUP.md)) must mandate **Azure Key Vault Premium** (`--sku premium`, Azure RBAC, Private Endpoint only) **soft-delete (`>= 90 days`)**, **purge protection**, **`az keyvault key backup` / BYOK CMK backups**, and **offline encrypted escrow backups** of the application-level `ML-KEM-1024` Root KEKs documented in `docs/runbooks/`.
