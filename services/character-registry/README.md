# `services/character-registry` — Canonical Character Registry, Encrypted PG 19+ Persistence & Temporal Replay Ledger

- **Module Path:** `github.com/ladrost/princesspink/services/character-registry`
- **Service Version:** [`VERSION`](VERSION) (`0.1.3`, release tag format `character-registry/v<VERSION>`)
- **Changelog:** [`CHANGELOG.md`](CHANGELOG.md)
- **Go Baseline:** Go 1.27.5+ (standalone Go module verified with `GOWORK=off` in CI; optional local gitignored `go.work`; Linux-only static `GOOS=linux` `CGO_ENABLED=0` binaries per [`ADR-0011`](../../docs/architecture/ADR-0011-go-as-sole-programming-language.md) & [`ADR-0023`](../../docs/architecture/ADR-0023-linux-binaries-only-for-dev-test-and-prod.md))
- **License:** [BSD-3-Clause](LICENSE)
- **Kubernetes Namespace / Private Subnet:** `character-sheet` / `snet-character-sheet` ([`ADR-0012`](../../docs/architecture/ADR-0012-private-subnet-isolation-and-encrypted-cloud-communication.md))
- **Eco Modus Tier:** `Tier 2B` (`gameplay-sheets`, [`ADR-0018`](../../docs/architecture/ADR-0018-eco-modus-on-demand-microservice-activation.md))
- **Governing Specifications:** [`docs/Concept.md`](../../docs/Concept.md), [`docs/domain/data-models.md` §5.4](../../docs/domain/data-models.md#54-bounded-context-4--character-identity-genetics-health-lineage--transfers-character_registry), [`docs/architecture/c4-model.md`](../../docs/architecture/c4-model.md), [`ADR-0001`](../../docs/architecture/ADR-0001-minimum-postgresql-version.md), [`ADR-0014`](../../docs/architecture/ADR-0014-compulsory-go-and-open-source-source-code-documentation.md), [`ADR-0017`](../../docs/architecture/ADR-0017-system-setup-and-bootstrap-process.md), [`ADR-0018`](../../docs/architecture/ADR-0018-eco-modus-on-demand-microservice-activation.md), [`ADR-0020`](../../docs/architecture/ADR-0020-character-desire-points-and-biological-recovery.md), [`ADR-0021`](../../docs/architecture/ADR-0021-female-breast-size-clinical-appearance-pregnancy-desire-and-mortality.md), [`ADR-0024`](../../docs/architecture/ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md), [`ADR-0025`](../../docs/architecture/ADR-0025-eu-gdpr-compliance-and-user-data-subject-rights.md)

---

## Purpose & Bounded Responsibility

`character-registry` is PrincessPink's sole authoritative persistence and temporal-replay microservice for Bounded Context 4 (`character_registry.*`):

- **Complete Encrypted PostgreSQL 19+ Persistence Foundation:** Owns and migrates all 30 normalized (`>=3NF`), strictly acyclic (`Levels 0–4`) tables in `character_registry.*` ([`docs/domain/data-models.md` §5.4](../../docs/domain/data-models.md#54-bounded-context-4--character-identity-genetics-health-lineage--transfers-character_registry)), enforcing `btree_gist` twin-cohort pregnancy exclusion (`COALESCE(gestation_cohort_id, id) WITH <>`), DAG cycle prevention in `character_parents`, single `LIVE_PRIMARY` partial unique constraints, bidirectional `PRE_PUBERTAL` breast-profile safety checks, dual-acceptance and archival irreversibility checks on `character_transfers`, and `ppenc1` AEAD / `hpke.MLKEM1024P384()` encryption across all sensitive columns and gamete SQLite DEKs.
- **Temporal Attribute Ledger & `GetCharacterStateAtSimTick`:** Enforces append-only immutability (`REVOKE UPDATE, DELETE` + triggers), `REPLAY_IMMUTABLE` write guards, deterministic point-in-time state reconstruction with zero future-tick leakage, `Concept.md` §2.8.3 reappearance-pregnancy `pregnancy_id` precedence inside `[started_at_sim, recovery_end_sim)`, post-`recovery_end_sim` baseline convergence, monotonic `rh_sensitized` carry-over, logical menstrual-cycle supersession, and `REALISTIC_FOG` clinical concealment.
- **Signed Read-Only Scientific SQLite Reference Verification:** Verifies `ML-DSA-65` + `SHA-384` signatures on `desire_reference_curves.sqlite` and `mammary_reference_curves.sqlite` against `manifest.json` before opening strictly as `?mode=ro&immutable=1` via pure-Go `modernc.org/sqlite` (`CGO_ENABLED=0`).
- **Transactional Outbox Relay (`SIMULATION_LIFECYCLE`):** Persists AEAD-encrypted `EventEnvelope` payloads inside caller transactions and relays them onto NATS JetStream stream `SIMULATION_LIFECYCLE` (`sim.>`, `character.>`, `roleplay.>`, `gamification.>`) with `Nats-Msg-Id` deduplication and W3C Trace Context propagation.

### Package Layout

| Package | Responsibility |
| :--- | :--- |
| **`cmd/character-registry`** | CLI entrypoint dispatching `serve`, `migrate`, `healthcheck`, and `version` with `-ldflags` build metadata and ordered Eco Modus `SIGTERM` graceful drain. |
| **`internal/config`** | Typed operational configuration embedding `libs/config` shared blocks (`ServiceInfo`, `ServerConfig`, `PostgresConfig`, dual isolated `EncryptionConfig` blocks for `CHARACTER_REGISTRY_*` and `SQLITE_GAMETES_*`, `NATSConfig`, `TelemetryConfig`, `LogConfig`, `EcoModeConfig`), `RefDataConfig`, and `OutboxConfig`. |
| **`internal/refdata`** | Pure-Go `modernc.org/sqlite` (`?mode=ro&immutable=1`) loader & `ML-DSA-65` + `SHA-384` verifier for `desire_reference_curves.sqlite` and `mammary_reference_curves.sqlite`. |
| **`internal/domain`** | Pure, zero-I/O domain entities, enumerations, `REPLAY_IMMUTABLE` & §2.8.3 maternal pregnancy allow-list validators, `ReconstructStateAtSimTick` deterministic point-in-time engine, and sentinel errors. |
| **`internal/service`** | Domain orchestration (`RegistryService`), `LineageService` & `CharacterTransferService` coordinators, durable JetStream consumers (`GDPRErasureConsumer`, `GovernanceEventConsumer`), `TransferExpirySweeper`, non-PII `EventEnvelope` construction, and consumer-side repository interfaces. |
| **`internal/transport`** | Thin Post-Quantum Hybrid mTLS gRPC server (`libs/proto/grpcutil`) registering `CharacterRegistryService`, `LineageService`, and `CharacterTransferService` handlers with sanitized status mapping. |
| **`internal/repository`** | Parameterized `pgx/v5` repositories, embedded forward-only PostgreSQL 19+ SQL migrations (`embed.FS`), `character_registry.encryption_keys` DEK keyring (`CHARACTER_REGISTRY_KEK_FILE`), `SQLITE_GAMETES_KEK_FILE` HPKE wrapping, `ppenc1` AEAD encryption, temporal ledger persistence, and transactional outbox store. |
| **`internal/outbox`** | Transactional encrypted outbox relay publishing non-PII `EventEnvelope` payloads onto NATS JetStream stream `SIMULATION_LIFECYCLE`. |

---

## Owned Schemas, Storage & Security Hardening

- **PostgreSQL 19+ Schema Owned (`character_registry.*`, 30 Normalized Acyclic Tables per [`docs/domain/data-models.md` §4.5 & §5.4](../../docs/domain/data-models.md#54-bounded-context-4--character-identity-genetics-health-lineage--transfers-character_registry)):**
  - **Level 0 (Roots):** `schema_migrations`, `encryption_keys`, `characters`, `medical_drug_catalog` (idempotently seeded `VIAGRA` → `MALE`, `CONTRACEPTION_PILL` → `FEMALE`), `outbox_events`
  - **Level 1:** `character_parents`, `character_genomes`, `character_generation_records`, `character_health_profiles`, `character_intercourse_profiles`, `character_female_reproductive_profiles`, `character_male_reproductive_profiles`, `character_breast_profiles`, `character_egg_reserves`, `character_medical_drugs`, `menstruation_cycles`, `group_character_participations`, `group_desire_checkpoints`, `ownership_agreements`, `npc_ownership_claims`, `character_transfers`, `weight_adjustments`, `health_adjustments`, `partner_bonds`, `lifecycle_events`, `roleplay_events`
  - **Level 2:** `simulation_runs`
  - **Level 3:** `ejaculation_records`, `pregnancies`
  - **Level 4:** `character_attribute_history`
  *(Reconciles earlier conceptual `P2-06` naming `character_fertility_profiles` / `character_egg_reserve_refs` / `character_ejaculation_refs` into the normalized §3.1 #3–#4 & §5.4 schema.)*
- **Column / Field Encryption (`ADR-0024`):** Isolated `CHARACTER_REGISTRY_KEK_FILE` wraps `character_registry.encryption_keys` via `hpke.MLKEM1024P384()`, protecting `characters.name_enc`, `character_genomes.{diploid_dna_enc,genetic_risk_markers_enc}`, `character_generation_records.{generation_params_enc,prng_seed_enc}`, `character_health_profiles.rp_lifestyle_profile_enc`, `character_male_reproductive_profiles.visual_preferences_enc`, `character_breast_profiles.breast_cancer_genetic_risk_enc`, `character_transfers.{reversion_reason_enc,note_enc,prior_group_seat_snapshot_enc}`, `weight_adjustments.reason_enc`, `health_adjustments.{previous_value_enc,new_value_enc,reason_enc}`, `lifecycle_events.payload_enc`, `roleplay_events.*_enc`, `simulation_runs.prng_seed_enc`, `pregnancies.contributing_factors_enc`, `character_attribute_history.{previous_value_enc,new_value_enc}` (`ScopedColumnAAD`), and `outbox_events.payload_enc`. Isolated `SQLITE_GAMETES_KEK_FILE` wraps unique per-artifact 256-bit DEKs in `character_egg_reserves.artifact_dek_wrapped` and `ejaculation_records.artifact_dek_wrapped`.
- **SQLite Artifacts Referenced (`?mode=ro&immutable=1`):** Signed `desire_reference_curves.sqlite` and `mammary_reference_curves.sqlite` verified via `manifest.json` (`ML-DSA-65` + `SHA-384`).
- **Database Hardening:** Distinct `character_registry_migrator` (DDL Jobs only; owns `character_registry` & relocated `btree_gist`) and `character_registry_app` (DML runtime pods only); `REVOKE UPDATE, DELETE` on append-only ledgers (`character_attribute_history`, `character_parents`, `character_genomes`, `character_generation_records`, `weight_adjustments`, `health_adjustments`, `lifecycle_events`, `roleplay_events`); `REVOKE DELETE` on `characters`, `encryption_keys`, `character_egg_reserves`, `menstruation_cycles`, `character_transfers`, `simulation_runs`, `ejaculation_records`, `pregnancies`; `SELECT`-only on `schema_migrations` and `medical_drug_catalog`.

---

## Network, RPC, HTTP, WebSocket & NATS Interfaces

- **gRPC Services (`SERVER_GRPC_PORT`, default `50051`):**
  - `princesspink.character.v1.CharacterRegistryService` (`GetCharacterStateAtSimTick`, `ListPlayerCharacters`, `ValidateSimulationPairAndTimelines`, `ValidateFemaleBiologicalWindow`, `EvaluateDesireState`, `VerifyEraAliveOwnedCharacter`, `VerifyUnownedNpcEligible`, `ApplyWeightAdjustment`, `ApplyHealthAdjustment`, `ToggleMedicalDrug`, `ClaimUnownedNpc`, `ResolveOwnershipAgreement`, `ListOwnershipAgreements`, `CollectUserDataExport`, `SealGroupTransfersIrreversible`) over mandatory cloud PQ Hybrid mTLS (`libs/proto/grpcutil`), plus `grpc.health.v1.Health` and `local`/`dev`-only `grpc.reflection.v1.ServerReflection`.
  - `princesspink.character.v1.LineageService` (`GetCharacterLineageTree`, `GetGroupLineageTree`, `ExpandLineageBranch`, `ListCharacterChildren`, `ListPlayerLineageRoots`) executing bounded PostgreSQL 19+ `WITH RECURSIVE ... CYCLE` traversal (`max_depth = 10`, `max_nodes = 250`) and projecting every non-owned relative strictly server-side into compile-time `oneof` `RedactedLineageNode(uuid, name, date_of_birth)`.
  - `princesspink.character.v1.CharacterTransferService` (`InitiateTransfer`, `AcceptTransfer`, `DeclineTransfer`, `ProlongTransfer`, `CancelTransfer`, `RevertGroupTransfer`, `GetTransfer`, `ListTransfers`) enforcing `GIFT`/`REQUEST` dual acceptance, lazy 7-day UTC expiration, up to `3×` `+7d` initiator-only prolongations, active-Group LIFO GM reversal, and immediate `OUTSIDE_GROUP` irreversibility.
  - **Outbound mTLS gRPC Dependencies:** Dials `user-admin` (`USER_ADMIN_GRPC_TARGET`) for synchronous RBAC/Group checks (`AuthorizationService`, `GroupService`) and GDPR Art. 19 downstream acknowledgments (`GdprService.RecordRecipientErasureAck`), and dials `chat-service` (`CHAT_SERVICE_GRPC_TARGET`) for synchronous bidirectional `chat.user_blocks` verification (`ChatService.CheckUsersBlocked`) on `REQUEST` transfers.
- **HTTP & Browser Routes (`SERVER_ADMIN_PORT`, default `9090`):**
  - **Public / Edge Browser Routes (`ADR-0013`):** `None` — internal backend microservice; zero public HTTP routes.
  - **Internal Management Probes (`:9090`):** `/healthz`, `/readyz`, and `/metrics` (Post-Quantum Hybrid HTTPS mTLS in cloud).
- **WebSocket Endpoints (`ADR-0022` Classification):** `None`.
- **NATS JetStream Streams & Subjects (`NATS_URL`):**
  - **Published Subjects (Stream `SIMULATION_LIFECYCLE`):** `character.history.appended`, `character.weight.updated`, `character.health.updated`, `character.medication.updated`, `character.ownership.claimed`, `character.ownership.agreed`, `character.transfer.initiated`, `character.transfer.prolonged`, `character.transfer.completed`, `character.transfer.reverted`, `character.transfer.cancelled`, `character.transfer.sealed_irreversible`.
  - **Consumed Subjects (Stream `USERS_GOVERNANCE`):**
    - `user.gdpr.erasure.completed` via durable pull consumer `character-registry-gdpr-erasure` (`DeliverAll`, `AckExplicit`), performing non-destructive `owner_user_id = NULL` detachment preserving shared `REPLAY_IMMUTABLE` lineages (`ADR-0025`).
    - `group.archived`, `user.banned`, and `user.gdpr.processing_restricted` via durable pull consumer `character-registry-governance` (`DeliverAll`, `AckExplicit`), idempotently sealing `COMPLETED` `IN_GROUP` transfers permanently non-reversible and canceling open `PENDING` offers (`GROUP_ENDED` / `USER_INACTIVE`).
- **Low-Cardinality Prometheus Metrics (`ADR-0004`):**
  - `princesspink_character_registry_outbox_published_events`
  - `princesspink_character_registry_outbox_relay_errors`
  - `princesspink_character_registry_gdpr_erasure_acks`
  - `princesspink_character_registry_gdpr_erasure_errors`
  - `princesspink_character_registry_governance_events`
  - `princesspink_character_registry_governance_errors`

---

## Eco Modus Tier & Lifecycle Behavior

- **Activation Tier (`ADR-0018`):** `Tier 2B` (`gameplay-sheets`).
- **Startup & Connection Pool Discipline:** Verifies `ML-DSA-65` + `SHA-384` signed reference SQLite datasets on startup, enforces PgBouncer-compatible low `pgxpool` `MinConns`, and unwraps `character_registry.encryption_keys` in memory.
- **Graceful `SIGTERM` Drain (`terminationGracePeriodSeconds: 60`):** `telemetry.Runtime.MarkNotReady()` (`/readyz` → `503`) → `grpcutil.Server.MarkNotServing()` → `GracefulStop` gRPC → `Relay.Shutdown` + `nc.Drain()` → `telemetry.Shutdown(ctx)` → close PG pool → zeroize `KeyRing`, `KEKPrivateKey`, and `GametesKEK`.

---

## CLI Subcommands

```bash
# Start the runtime CharacterRegistryService gRPC server & SIMULATION_LIFECYCLE outbox relay
character-registry serve

# Verify PostgreSQL 19+ baseline, apply 30-table character_registry.* migrations, and initialize encryption_keys
character-registry migrate

# Probe local loopback /readyz endpoint inside shell-less distroless containers
character-registry healthcheck

# Print embedded semantic version, Git commit, and UTC build timestamp
character-registry version
```

---

## Operational Configuration (`libs/config` & `*_FILE` Secrets)

| Variable Group | Environment Variables (`*_FILE` supported for secrets) | Purpose / Defaults |
| :--- | :--- | :--- |
| **Service Identity** | `SERVICE_NAME`, `SERVICE_NAMESPACE`, `ENVIRONMENT`, `SERVICE_INSTANCE_ID` | Canonical microservice name, namespace (`character-sheet`), deployment tier (`local`, `dev`, `staging`, `prod`), and instance ID. |
| **Server & TLS** | `SERVER_HOST`, `SERVER_HTTP_PORT`, `SERVER_GRPC_PORT`, `SERVER_ADMIN_PORT`, `SERVER_*_TIMEOUT`, `SERVER_TLS_*`, `SERVER_MTLS_ENABLED`, `TLS_PQ_REQUIRED`, `TLS_ALLOW_PURE_MLKEM1024` | Listener ports (`50051`/`9090`), timeouts, and mandatory cloud PQ Hybrid TLS 1.3 / mTLS (`ADR-0012`, `ADR-0024`). |
| **PostgreSQL 19+** | `DB_HOST`, `DB_PORT`, `DB_NAME`, `DB_USER`, `DB_PASSWORD[_FILE]`, `DB_DSN[_FILE]`, `DB_AUTH_MODE`, `DB_SSLMODE`, `DB_SSLROOTCERT_FILE`, `DB_TLS_MIN_VERSION`, `DB_IO_METHOD`, `DB_IO_MIN_WORKERS`, `DB_IO_MAX_WORKERS`, `DB_POOL_*` | PG 19+ (`io_method=worker`), `verify-full` TLS 1.3, and PgBouncer-safe pool sizing (`ADR-0001`). |
| **Quantum-Safe Encryption** | `CHARACTER_REGISTRY_KEK_FILE`, `CHARACTER_REGISTRY_ENCRYPTION_AEAD_ALG`, `CHARACTER_REGISTRY_TLS_PQ_REQUIRED`, `SQLITE_GAMETES_KEK_FILE`, `SQLITE_GAMETES_ENCRYPTION_AEAD_ALG`, `SQLITE_GAMETES_TLS_PQ_REQUIRED` | Dual isolated Root KEKs (`character_registry.*` schema DEKs vs. per-artifact gamete SQLite DEKs; `ADR-0024`). |
| **Reference Datasets** | `REFDATA_DIR`, `REFDATA_MANIFEST_PATH`, `DESIRE_REFERENCE_CURVES_PATH`, `MAMMARY_REFERENCE_CURVES_PATH`, `REFDATA_VERIFY_ON_STARTUP` | Signed read-only SQLite reference datasets (`?mode=ro&immutable=1`, `ML-DSA-65` + `SHA-384` verified; `ADR-0020`, `ADR-0021`). |
| **NATS Outbox** | `NATS_URL`, `NATS_TLS_*`, `NATS_MTLS_ENABLED`, `OUTBOX_STREAM_NAME`, `OUTBOX_POLL_INTERVAL`, `OUTBOX_BATCH_SIZE`, `OUTBOX_PUBLISH_TIMEOUT` | Encrypted `SIMULATION_LIFECYCLE` outbox relay (`default: 500ms / 100 / 5s`). |
| **Upstream Clients** | `USER_ADMIN_GRPC_TARGET`, `CHAT_SERVICE_GRPC_TARGET`, `REQUIRE_GM_MFA`, `USER_ADMIN_CALL_TIMEOUT`, `CHAT_SERVICE_CALL_TIMEOUT`, `GRPC_CLIENT_TLS_*`, `GRPC_CLIENT_MTLS_ENABLED` | Outbound mTLS gRPC targets to `user-admin` (`AuthorizationService`, `GroupService`, `GdprService`) and `chat-service` (`ChatService.CheckUsersBlocked`). |
| **GDPR Consumer** | `CHARACTER_REGISTRY_GDPR_CONSUMER_ENABLED`, `CHARACTER_REGISTRY_GDPR_STREAM_NAME`, `CHARACTER_REGISTRY_GDPR_CONSUMER_NAME`, `CHARACTER_REGISTRY_GDPR_POLL_TIMEOUT`, `CHARACTER_REGISTRY_GDPR_BATCH_SIZE` | Durable JetStream pull consumer processing `user.gdpr.erasure.completed` (`ADR-0025`). |
| **Governance & Transfer Policy** | `CHARACTER_REGISTRY_GOVERNANCE_CONSUMER_ENABLED`, `CHARACTER_REGISTRY_GOVERNANCE_*`, `CHARACTER_REGISTRY_TRANSFER_MAX_PENDING_REQUESTS`, `CHARACTER_REGISTRY_TRANSFER_DECLINE_COOLDOWN`, `CHARACTER_REGISTRY_TRANSFER_SWEEPER_ENABLED`, `CHARACTER_REGISTRY_TRANSFER_SWEEP_*` | Durable `USERS_GOVERNANCE` consumer (`group.archived`, `user.banned`, `user.gdpr.processing_restricted`), REQUEST quotas/cooldowns, and while-awake lazy-expiry sweeper (`Concept.md` §2.11). |
| **Observability & Logging** | `OTEL_EXPORTER_OTLP_*`, `OTEL_TRACE_SAMPLE_RATIO`, `TELEMETRY_*`, `LOG_LEVEL`, `LOG_FORMAT`, `LOG_ADD_SOURCE` | OTel W3C tracing, Prometheus `/metrics`, and `log/slog` JSON stdout logging (`ADR-0003`, `ADR-0004`). |
| **Eco Modus** | `ECO_MODE_ENABLED`, `ECO_MODE_PROFILE`, `ECO_MODE_IDLE_COOLDOWN`, `ECO_MODE_LOGOUT_COOLDOWN`, `ECO_MODE_WAKE_TIMEOUT`, `ECO_MODE_SHUTDOWN_GRACE_PERIOD` | Scale-to-zero drain, wake SLO, and policy settings (`ADR-0018`). |

---

## Local Verification Commands

```bash
# Full CI quality gate (fmt-check, goimports-check, vet, lint, gosec, test-cover [70%–90% coverage + -race], vuln)
GOWORK=off make check SERVICE=character-registry

# Run Linux race-enabled tests and enforce 70%–90% statement coverage
GOWORK=off make test-cover SERVICE=character-registry

# Render Go package documentation across all internal packages
GOWORK=off make doc SERVICE=character-registry

# Build static Linux binary with embedded VERSION/Commit/BuildDate
GOWORK=off make build SERVICE=character-registry

# Run containerized Testcontainers integration tests (postgres:19-alpine + NATS JetStream)
GOWORK=off make test-integration SERVICE=character-registry

# Run JetBrains Qodana Go static analysis
make qodana SERVICE=character-registry

# Build and Trivy-scan static Linux container image
make docker-build SERVICE=character-registry
make docker-scan SERVICE=character-registry
```

---

## Related ADRs

- [`ADR-0001`](../../docs/architecture/ADR-0001-minimum-postgresql-version.md) — Minimum PostgreSQL 19+ baseline (`uuidv7()`, `RETURNING OLD, NEW`, `io_method=worker`).
- [`ADR-0003`](../../docs/architecture/ADR-0003-shared-logging-library.md) & [`ADR-0004`](../../docs/architecture/ADR-0004-shared-opentelemetry-observability.md) — Shared non-PII `log/slog` logging & OpenTelemetry observability.
- [`ADR-0005`](../../docs/architecture/ADR-0005-shared-grpc-protobuf-contracts.md) & [`ADR-0006`](../../docs/architecture/ADR-0006-shared-configuration-library.md) — `libs/proto` gRPC contracts & `libs/config` typed loading.
- [`ADR-0007`](../../docs/architecture/ADR-0007-shared-uuid-utilities.md) — RFC 9562 UUIDv7 utilities.
- [`ADR-0011`](../../docs/architecture/ADR-0011-go-as-sole-programming-language.md) & [`ADR-0023`](../../docs/architecture/ADR-0023-linux-binaries-only-for-dev-test-and-prod.md) — Pure-Go sole programming language & Linux-only static binaries (`CGO_ENABLED=0`).
- [`ADR-0012`](../../docs/architecture/ADR-0012-private-subnet-isolation-and-encrypted-cloud-communication.md) & [`ADR-0024`](../../docs/architecture/ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md) — Private subnet isolation, PQ Hybrid TLS 1.3/mTLS, `ppenc1` column AEAD & HPKE `ML-KEM-1024+P-384` wrapping.
- [`ADR-0014`](../../docs/architecture/ADR-0014-compulsory-go-and-open-source-source-code-documentation.md) — Compulsory Go & open-source source code documentation standards.
- [`ADR-0017`](../../docs/architecture/ADR-0017-system-setup-and-bootstrap-process.md) — Idempotent `migrate` Job & `character_registry_migrator` vs. `character_registry_app` least-privilege split.
- [`ADR-0018`](../../docs/architecture/ADR-0018-eco-modus-on-demand-microservice-activation.md) — Eco Modus Tier 2B activation, `/readyz` probes & `SIGTERM` graceful drain.
- [`ADR-0020`](../../docs/architecture/ADR-0020-character-desire-points-and-biological-recovery.md) & [`ADR-0021`](../../docs/architecture/ADR-0021-female-breast-size-clinical-appearance-pregnancy-desire-and-mortality.md) — Desire Points & clinical female mammary curves, `group_desire_checkpoints` & §2.8.3 pregnancy-mutable maternal allow-list.
- [`ADR-0025`](../../docs/architecture/ADR-0025-eu-gdpr-compliance-and-user-data-subject-rights.md) — EU GDPR non-destructive character detachment preserving shared `REPLAY_IMMUTABLE` lineages.
