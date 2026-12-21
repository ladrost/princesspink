# `tools/refdata` — Signed Read-Only Scientific Reference SQLite Builder & Verifier

- **Module Path:** `github.com/ladrost/princesspink/tools/refdata`
- **Module Version:** [`VERSION`](VERSION) (`0.1.1`, release tag format `tools/refdata/v<VERSION>`)
- **Changelog:** [`CHANGELOG.md`](CHANGELOG.md)
- **Go Baseline:** Go 1.27.5+ (standalone Go module verified with `GOWORK=off`; Linux-only static `GOOS=linux` `CGO_ENABLED=0` binaries per [`ADR-0011`](../../docs/architecture/ADR-0011-go-as-sole-programming-language.md) & [`ADR-0023`](../../docs/architecture/ADR-0023-linux-binaries-only-for-dev-test-and-prod.md))
- **License:** [BSD-3-Clause](LICENSE)
- **Governing Specifications:** [`ADR-0014`](../../docs/architecture/ADR-0014-compulsory-go-and-open-source-source-code-documentation.md), [`ADR-0020`](../../docs/architecture/ADR-0020-character-desire-points-and-biological-recovery.md), [`ADR-0021`](../../docs/architecture/ADR-0021-female-breast-size-clinical-appearance-pregnancy-desire-and-mortality.md), [`ADR-0024`](../../docs/architecture/ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md), [`docs/domain/data-models.md` §6.3](../../docs/domain/data-models.md#63-versioned-read-only-scientific-reference-sqlite-datasets), [`docs/BIOLOGY_SCIENTIST_GUIDE.md`](../../docs/BIOLOGY_SCIENTIST_GUIDE.md)

---

## Purpose & Responsibility

`tools/refdata` deterministically builds, `ML-DSA-65` + `SHA-384` signs, and cryptographically verifies PrincessPink's immutable read-only scientific SQLite reference datasets under [`data/refdata/`](../../data/refdata/) so downstream character-sheet and simulation microservices never hardcode biological constants.

### Datasets Produced (Phase 2)

| Dataset File | Version | Governing Spec & Citations | Normalized `STRICT` Tables |
| :--- | :---: | :--- | :--- |
| **`desire_reference_curves.sqlite`** | `1.0.0` (`schema_version=1`) | [`ADR-0020`](../../docs/architecture/ADR-0020-character-desire-points-and-biological-recovery.md), [`docs/BIOLOGY_SCIENTIST_GUIDE.md`](../../docs/BIOLOGY_SCIENTIST_GUIDE.md) | `dataset_metadata`, `desire_bounds_config` (`min_multiplier=0.05`, `max_multiplier=3.00`), `base_dp_curves`, `base_recovery_curves`, `encounter_dp_costs`, `biological_recovery_modifiers`, `diurnal_circadian_curves` |
| **`mammary_reference_curves.sqlite`** | `1.0.0` (`schema_version=1`) | [`ADR-0021`](../../docs/architecture/ADR-0021-female-breast-size-clinical-appearance-pregnancy-desire-and-mortality.md), [`docs/BIOLOGY_SCIENTIST_GUIDE.md`](../../docs/BIOLOGY_SCIENTIST_GUIDE.md) | `dataset_metadata`, `mammary_bounds_config` (`comfort_factor` `0.35–1.00`), `mammary_volume_curves`, `mammary_size_band_thresholds`, `mammary_firmness_curves`, `gestational_mammogenesis_curves`, `mastalgia_comfort_curve`, `male_visual_preference_priors`, `male_age_visual_reactivity_curves`, `breast_cancer_hazard_curves`, `breast_cancer_hazard_ratios` |

---

## Cryptographic Verification Model (`ADR-0024`)

1. **Zero Private Keys in Git:** Private `ML-DSA-65` signing keys live strictly outside Git (locally in `.local/secrets/refdata-signing-key`, mode `0600`); only the SPKI public verifying key is embedded in `data/refdata/manifest.json`.
2. **Whole-File Integrity (`manifest.json`):** `libs/crypto` verifies the SHA-384 digest and FIPS 204 `ML-DSA-65` signature of the entire sealed `.sqlite` file, catching any 1-bit modification anywhere on disk.
3. **In-Database Canonical Table Integrity (`?mode=ro&immutable=1`):** Each `.sqlite` file is opened strictly via pure-Go `modernc.org/sqlite` (`CGO_ENABLED=0`) with `?mode=ro&immutable=1`, its `dataset_metadata` row is checked against `manifest.json`, and its deterministic canonical schema + sorted-row digest is verified via `crypto.VerifyManifestAndContent`.

---

## CLI Usage & Local Gates

```bash
# Verify committed Phase 2 datasets + run live bit-flip tamper detection test
make refdata-verify

# Rebuild and re-sign Phase 2 datasets using untracked .local/secrets/refdata-signing-key
make refdata-build

# Run full scoped Go CI gate and documentation checks on tools/refdata
GOWORK=off make check MODULE=tools/refdata
GOWORK=off make doc MODULE=tools/refdata
```
