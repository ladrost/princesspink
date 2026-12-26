# Signed Read-Only Scientific Reference Datasets (`data/refdata/`)

This directory holds PrincessPink's **immutable, SHA-384 & FIPS 204 `ML-DSA-65`-signed** scientific SQLite reference datasets ([`ADR-0020`](../../docs/architecture/ADR-0020-character-desire-points-and-biological-recovery.md), [`ADR-0021`](../../docs/architecture/ADR-0021-female-breast-size-clinical-appearance-pregnancy-desire-and-mortality.md), [`ADR-0024`](../../docs/architecture/ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md), [`docs/domain/data-models.md` §6.3](../../docs/domain/data-models.md#63-versioned-read-only-scientific-reference-sqlite-datasets)).

## Artifacts

- **`desire_reference_curves.sqlite`** (`v1.0.0`, `schema_version=1`) — Desire Points ceilings, age/gender recovery curves, encounter costs, `biological_recovery_modifiers` (`min_multiplier=0.05`, `max_multiplier=3.00`), diurnal circadian curves, and `REALISTIC_FOG` labels (`ADR-0020`).
- **`mammary_reference_curves.sqlite`** (`v1.0.0`, `schema_version=1`) — Lifespan clinical mammary volume & firmness contours, `PRE_PUBERTAL` (`0 mL`) child-safety lock, gestational expansion & mastalgia `comfort_factor` (`0.35–1.00`), adult male visual preference priors & dual-age reactivity curves, and `sim-mortality` breast-cancer baseline hazard & hazard-ratio tables (`ADR-0021`).
- **`manifest.json`** — Signed dataset manifest carrying **public** `ML-DSA-65` SPKI verifying keys (`signing_key_id: princesspink-refdata-mldsa65-2026-v1`) and whole-file + embedded canonical-table `SHA-384` / `ML-DSA-65` signatures. **Zero private keys are ever committed to Git.**
- **Planned Phase 3–4 Signed Datasets ([`docs/domain/data-models.md` §6.3](../../docs/domain/data-models.md#63-versioned-read-only-scientific-reference-sqlite-datasets)):** `genetics_reference.sqlite`, `reproduction_cycle_curves.sqlite`, `roleplay_modifier_curves.sqlite`, **`economy_reference_curves.sqlite`** (exact integer Love Pound `1 LP = 100 lp` contraceptive/clinical pricing, founder starting endowments, monthly income, and age-stepped child-support curves per [`ADR-0026`](../../docs/architecture/ADR-0026-ingame-currency-love-pound-pricing-child-support-and-economy.md)), `obstetrics_prenatal_curves.sqlite`, `health_mortality_curves.sqlite`, and `gamification_progression_curves.sqlite`.

## Verification

Every consuming microservice verifies `manifest.json` and embedded `dataset_metadata` via `libs/crypto` before opening these files strictly as `?mode=ro&immutable=1` using pure-Go `modernc.org/sqlite` (`CGO_ENABLED=0`). Run local verification (including automated 1-bit tamper failure checks):

```bash
make refdata-verify
```
