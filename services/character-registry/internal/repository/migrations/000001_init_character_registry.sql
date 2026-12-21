-- SPDX-License-Identifier: BSD-3-Clause
-- PrincessPink — Bounded Context 4 (`character_registry.*`) Authoritative PostgreSQL 19+ Schema
--
-- Governing Specifications:
--   - docs/domain/data-models.md §4.5 & §5.4 (30 normalized >=3NF tables, strictly acyclic L0 -> L1 -> L2 -> L3 -> L4)
--   - ADR-0001 (PostgreSQL 19+, native uuidv7(), ON CONFLICT DO SELECT)
--   - ADR-0017 (Least-privilege character_registry_migrator vs character_registry_app separation)
--   - ADR-0020 (Character Desire Points, 0/0 pre-pubertal lock, REPLAY_IMMUTABLE group_desire_checkpoints)
--   - ADR-0021 (Female breast size clinical profile, bidirectional PRE_PUBERTAL safety checks, male visual preferences)
--   - ADR-0024 (Four-layer quantum-safe cryptography: Tier 0..2 ppenc1 column AEAD & HPKE ML-KEM-1024+P-384 DEK wrapping)

DO $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM pg_namespace WHERE nspname = 'character_registry') THEN
        CREATE SCHEMA character_registry;
    END IF;

    IF NOT EXISTS (SELECT 1 FROM pg_extension WHERE extname = 'btree_gist') THEN
        CREATE EXTENSION IF NOT EXISTS btree_gist SCHEMA character_registry;
    END IF;
END
$$;

-- =============================================================================
-- SHARED IMMUTABILITY TRIGGER HELPER
-- =============================================================================

CREATE OR REPLACE FUNCTION character_registry.fn_reject_immutable_mutation()
RETURNS TRIGGER
LANGUAGE plpgsql
SET search_path = character_registry, pg_catalog
AS $$
BEGIN
    RAISE EXCEPTION 'table %.% is append-only/immutable: % forbidden', TG_TABLE_SCHEMA, TG_TABLE_NAME, TG_OP
        USING ERRCODE = 'check_violation';
END
$$;

-- =============================================================================
-- LEVEL 0 — Infrastructure & Root Tables (Zero Foreign Keys)
-- =============================================================================

-- 1. character_registry.schema_migrations
CREATE TABLE IF NOT EXISTS character_registry.schema_migrations (
    version    BIGINT      PRIMARY KEY,
    applied_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

COMMENT ON TABLE character_registry.schema_migrations IS
    'Forward-only SQL migration ledger owned exclusively by character_registry_migrator (ADR-0017).';

-- 2. character_registry.encryption_keys
CREATE TABLE IF NOT EXISTS character_registry.encryption_keys (
    key_version SMALLINT    PRIMARY KEY CHECK (key_version >= 1),
    dek_id      UUID        NOT NULL UNIQUE DEFAULT uuidv7(),
    wrap_alg    TEXT        NOT NULL CHECK (wrap_alg IN ('HPKE_MLKEM1024_P384_AES256GCM', 'AZURE_HSM_CMK')),
    wrapped_dek BYTEA       NOT NULL,
    aead_alg    TEXT        NOT NULL CHECK (aead_alg IN ('AES_256_GCM', 'XCHACHA20_POLY1305')),
    status      TEXT        NOT NULL CHECK (status IN ('ACTIVE', 'DECRYPT_ONLY', 'RETIRED')),
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    rotated_at  TIMESTAMPTZ
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_character_registry_encryption_keys_single_active
    ON character_registry.encryption_keys (status)
    WHERE status = 'ACTIVE';

COMMENT ON TABLE character_registry.encryption_keys IS
    'Per-schema quantum-safe DEK keyring wrapped by isolated CHARACTER_REGISTRY_KEK_FILE (ADR-0024); REVOKE DELETE from character_registry_app.';

-- 3. character_registry.characters
CREATE TABLE IF NOT EXISTS character_registry.characters (
    id                     UUID        PRIMARY KEY DEFAULT uuidv7(),
    owner_user_id          UUID,
    origin_group_id        UUID,
    creation_source        TEXT        NOT NULL CHECK (creation_source IN ('CONCEPTION', 'SYSTEM_SEED', 'GM_NPC', 'PLAYER_NEW_FAMILY', 'PLAYER_GROUP_JOIN')),
    name_enc               BYTEA,
    gender                 TEXT        NOT NULL CHECK (gender IN ('FEMALE', 'MALE')),
    blood_type             TEXT        NOT NULL CHECK (blood_type IN ('A+', 'A-', 'B+', 'B-', 'AB+', 'AB-', 'O+', 'O-')),
    lifecycle_state        TEXT        NOT NULL CHECK (lifecycle_state IN ('CONCEIVED', 'GESTATING', 'ALIVE', 'DECEASED')),
    life_simulation_status TEXT        NOT NULL DEFAULT 'LIVE_SIMULATING' CHECK (life_simulation_status IN ('LIVE_SIMULATING', 'COMPLETED')),
    simulated_until_sim    TIMESTAMPTZ,
    conceived_at_sim       TIMESTAMPTZ,
    date_of_birth          DATE,
    date_of_death          DATE,
    natural_cause_category TEXT        CHECK (natural_cause_category IS NULL OR natural_cause_category IN (
        'BREAST_NEOPLASM_NATURAL', 'CARDIOVASCULAR_NATURAL', 'SENESCENCE_NATURAL',
        'METABOLIC_NATURAL', 'RESPIRATORY_NATURAL', 'INFECTIOUS_NATURAL',
        'OTHER_NATURAL', 'PRENATAL_LOSS'
    )),
    height_cm              REAL        CHECK (height_cm IS NULL OR height_cm > 0),
    weight_kg              REAL        CHECK (weight_kg IS NULL OR weight_kg > 0),
    created_at             TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at             TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT chk_characters_birth_before_death CHECK (date_of_birth IS NULL OR date_of_death IS NULL OR date_of_death >= date_of_birth),
    CONSTRAINT chk_characters_death_cause_only_deceased CHECK (lifecycle_state = 'DECEASED' OR natural_cause_category IS NULL)
);

CREATE INDEX IF NOT EXISTS idx_characters_owner_user
    ON character_registry.characters (owner_user_id)
    WHERE owner_user_id IS NOT NULL;

CREATE INDEX IF NOT EXISTS idx_characters_origin_group
    ON character_registry.characters (origin_group_id)
    WHERE origin_group_id IS NOT NULL;

CREATE INDEX IF NOT EXISTS idx_characters_unowned_era_lookup
    ON character_registry.characters (date_of_birth, date_of_death)
    WHERE owner_user_id IS NULL AND date_of_birth IS NOT NULL;

CREATE OR REPLACE FUNCTION character_registry.fn_characters_protect_immutability()
RETURNS TRIGGER
LANGUAGE plpgsql
SET search_path = character_registry, pg_catalog
AS $$
BEGIN
    IF OLD.id IS DISTINCT FROM NEW.id
        OR OLD.creation_source IS DISTINCT FROM NEW.creation_source
        OR OLD.gender IS DISTINCT FROM NEW.gender
        OR OLD.blood_type IS DISTINCT FROM NEW.blood_type
        OR OLD.origin_group_id IS DISTINCT FROM NEW.origin_group_id
        OR OLD.conceived_at_sim IS DISTINCT FROM NEW.conceived_at_sim THEN
        RAISE EXCEPTION 'immutable core character attributes (id, creation_source, gender, blood_type, origin_group_id, conceived_at_sim) cannot be modified'
            USING ERRCODE = 'check_violation';
    END IF;

    IF OLD.date_of_birth IS NOT NULL AND OLD.date_of_birth IS DISTINCT FROM NEW.date_of_birth THEN
        RAISE EXCEPTION 'date_of_birth is permanently immutable once recorded'
            USING ERRCODE = 'check_violation';
    END IF;

    IF OLD.life_simulation_status = 'COMPLETED' THEN
        IF NEW.life_simulation_status IS DISTINCT FROM OLD.life_simulation_status
            OR NEW.date_of_death IS DISTINCT FROM OLD.date_of_death
            OR NEW.natural_cause_category IS DISTINCT FROM OLD.natural_cause_category
            OR NEW.height_cm IS DISTINCT FROM OLD.height_cm
            OR NEW.simulated_until_sim IS DISTINCT FROM OLD.simulated_until_sim THEN
            RAISE EXCEPTION 'COMPLETED character lifecycle_status, death metadata, height_cm, and simulated_until_sim are permanently REPLAY_IMMUTABLE'
                USING ERRCODE = 'check_violation';
        END IF;
    END IF;

    RETURN NEW;
END
$$;

DROP TRIGGER IF EXISTS trg_characters_protect_immutability ON character_registry.characters;
CREATE TRIGGER trg_characters_protect_immutability
    BEFORE UPDATE ON character_registry.characters
    FOR EACH ROW
    EXECUTE FUNCTION character_registry.fn_characters_protect_immutability();

DROP TRIGGER IF EXISTS trg_characters_forbid_delete ON character_registry.characters;
CREATE TRIGGER trg_characters_forbid_delete
    BEFORE DELETE ON character_registry.characters
    FOR EACH ROW
    EXECUTE FUNCTION character_registry.fn_reject_immutable_mutation();

COMMENT ON TABLE character_registry.characters IS
    'Authoritative canonical character identity and lifecycle metadata (docs/domain/data-models.md §5.4).';
COMMENT ON COLUMN character_registry.characters.name_enc IS
    'TIER_2_COLUMN_ENCRYPTED: ppenc1 AEAD ciphertext bound to character id; RedactedLineageNode exposes strictly id, name_enc, and date_of_birth.';

-- 4. character_registry.medical_drug_catalog
CREATE TABLE IF NOT EXISTS character_registry.medical_drug_catalog (
    drug_code       TEXT    PRIMARY KEY,
    display_name    TEXT    NOT NULL,
    eligible_gender TEXT    NOT NULL CHECK (eligible_gender IN ('MALE', 'FEMALE', 'ALL')),
    is_active       BOOLEAN NOT NULL DEFAULT true
);

INSERT INTO character_registry.medical_drug_catalog (drug_code, display_name, eligible_gender, is_active)
VALUES
    ('VIAGRA', 'Viagra (PDE5 Inhibitor)', 'MALE', true),
    ('CONTRACEPTION_PILL', 'Oral Contraception Pill', 'FEMALE', true)
ON CONFLICT (drug_code) DO NOTHING;

COMMENT ON TABLE character_registry.medical_drug_catalog IS
    'Normalized gender-eligibility reference catalog for systemic medications (docs/domain/data-models.md §5.4).';

-- 5. character_registry.outbox_events
CREATE TABLE IF NOT EXISTS character_registry.outbox_events (
    id           UUID        PRIMARY KEY DEFAULT uuidv7(),
    subject      TEXT        NOT NULL CHECK (char_length(trim(subject)) > 0),
    payload_enc  BYTEA       NOT NULL,
    headers      JSONB       NOT NULL DEFAULT '{}'::jsonb,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    published_at TIMESTAMPTZ
);

CREATE INDEX IF NOT EXISTS idx_character_registry_outbox_events_unpublished
    ON character_registry.outbox_events (created_at)
    WHERE published_at IS NULL;

COMMENT ON TABLE character_registry.outbox_events IS
    'Transactional encrypted outbox relayed to NATS JetStream stream SIMULATION_LIFECYCLE (ADR-0024).';
COMMENT ON COLUMN character_registry.outbox_events.payload_enc IS
    'TIER_2_COLUMN_ENCRYPTED: ppenc1 AEAD ciphertext of commonv1.EventEnvelope bytes.';

-- =============================================================================
-- LEVEL 1 — Profiles, Lineage DAG, Participation, Agreements, Transfers & Events
-- =============================================================================

-- 6. character_registry.character_parents
CREATE TABLE IF NOT EXISTS character_registry.character_parents (
    child_character_id  UUID        NOT NULL REFERENCES character_registry.characters(id),
    parent_role         TEXT        NOT NULL CHECK (parent_role IN ('MOTHER', 'FATHER')),
    parent_character_id UUID        NOT NULL REFERENCES character_registry.characters(id),
    created_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (child_character_id, parent_role),
    UNIQUE (child_character_id, parent_character_id),
    CHECK (child_character_id <> parent_character_id)
);

CREATE INDEX IF NOT EXISTS idx_character_parents_parent_child
    ON character_registry.character_parents (parent_character_id, child_character_id);

CREATE OR REPLACE FUNCTION character_registry.fn_character_parents_before_insert()
RETURNS TRIGGER
LANGUAGE plpgsql
SET search_path = character_registry, pg_catalog
AS $$
DECLARE
    v_child_source      TEXT;
    v_child_conceived   TIMESTAMPTZ;
    v_parent_gender     TEXT;
    v_parent_dob        DATE;
    v_cycle_detected    BOOLEAN;
BEGIN
    SELECT creation_source, conceived_at_sim
      INTO v_child_source, v_child_conceived
      FROM character_registry.characters
     WHERE id = NEW.child_character_id;

    IF v_child_source IS NULL THEN
        RAISE EXCEPTION 'child character % not found', NEW.child_character_id
            USING ERRCODE = 'foreign_key_violation';
    END IF;
    IF v_child_source <> 'CONCEPTION' THEN
        RAISE EXCEPTION 'only CONCEPTION characters may carry biological parents (got %)', v_child_source
            USING ERRCODE = 'check_violation';
    END IF;

    SELECT gender, date_of_birth
      INTO v_parent_gender, v_parent_dob
      FROM character_registry.characters
     WHERE id = NEW.parent_character_id;

    IF v_parent_gender IS NULL THEN
        RAISE EXCEPTION 'parent character % not found', NEW.parent_character_id
            USING ERRCODE = 'foreign_key_violation';
    END IF;
    IF NEW.parent_role = 'MOTHER' AND v_parent_gender <> 'FEMALE' THEN
        RAISE EXCEPTION 'MOTHER parent_role requires FEMALE gender'
            USING ERRCODE = 'check_violation';
    END IF;
    IF NEW.parent_role = 'FATHER' AND v_parent_gender <> 'MALE' THEN
        RAISE EXCEPTION 'FATHER parent_role requires MALE gender'
            USING ERRCODE = 'check_violation';
    END IF;
    IF v_parent_dob IS NULL OR v_child_conceived IS NULL OR (v_parent_dob::timestamp AT TIME ZONE 'UTC') >= v_child_conceived THEN
        RAISE EXCEPTION 'parent birth date must strictly precede child conception timestamp for DAG acyclicity'
            USING ERRCODE = 'check_violation';
    END IF;

    WITH RECURSIVE ancestors(node_id) AS (
        SELECT NEW.parent_character_id
        UNION
        SELECT cp.parent_character_id
          FROM character_registry.character_parents cp
          JOIN ancestors a ON cp.child_character_id = a.node_id
    )
    SELECT EXISTS(SELECT 1 FROM ancestors WHERE node_id = NEW.child_character_id)
      INTO v_cycle_detected;

    IF v_cycle_detected THEN
        RAISE EXCEPTION 'biological parentage DAG cycle detected involving % and %', NEW.child_character_id, NEW.parent_character_id
            USING ERRCODE = 'check_violation';
    END IF;

    RETURN NEW;
END
$$;

DROP TRIGGER IF EXISTS trg_character_parents_before_insert ON character_registry.character_parents;
CREATE TRIGGER trg_character_parents_before_insert
    BEFORE INSERT ON character_registry.character_parents
    FOR EACH ROW
    EXECUTE FUNCTION character_registry.fn_character_parents_before_insert();

DROP TRIGGER IF EXISTS trg_character_parents_immutable ON character_registry.character_parents;
CREATE TRIGGER trg_character_parents_immutable
    BEFORE UPDATE OR DELETE ON character_registry.character_parents
    FOR EACH ROW
    EXECUTE FUNCTION character_registry.fn_reject_immutable_mutation();

COMMENT ON TABLE character_registry.character_parents IS
    'Acyclic biological parentage DAG edges preventing self-references, chronological violations, and cycles (docs/domain/data-models.md §4.2, §5.4).';

-- 7. character_registry.character_genomes
CREATE TABLE IF NOT EXISTS character_registry.character_genomes (
    character_id              UUID        PRIMARY KEY REFERENCES character_registry.characters(id),
    diploid_dna_enc           BYTEA       NOT NULL,
    genetic_risk_markers_enc  BYTEA       NOT NULL,
    abo_alleles               TEXT        NOT NULL CHECK (abo_alleles IN ('AA', 'AO', 'BB', 'BO', 'AB', 'OO')),
    rhd_alleles               TEXT        NOT NULL CHECK (rhd_alleles IN ('DD', 'Dd', 'dd')),
    chromosomal_viability_score REAL      NOT NULL CHECK (chromosomal_viability_score BETWEEN 0 AND 1),
    lethal_recessive_load     REAL        NOT NULL CHECK (lethal_recessive_load >= 0),
    genome_schema_version     TEXT        NOT NULL,
    service_version           TEXT        NOT NULL,
    created_at                TIMESTAMPTZ NOT NULL DEFAULT now()
);

DROP TRIGGER IF EXISTS trg_character_genomes_immutable ON character_registry.character_genomes;
CREATE TRIGGER trg_character_genomes_immutable
    BEFORE UPDATE OR DELETE ON character_registry.character_genomes
    FOR EACH ROW
    EXECUTE FUNCTION character_registry.fn_reject_immutable_mutation();

COMMENT ON TABLE character_registry.character_genomes IS
    'Immutable 23-pair diploid genome and hereditary risk markers encrypted via CHARACTER_REGISTRY_KEK_FILE (ADR-0024).';
COMMENT ON COLUMN character_registry.character_genomes.diploid_dna_enc IS
    'TIER_2_COLUMN_ENCRYPTED: ppenc1 AEAD ciphertext over 23-pair binary diploid encoding.';
COMMENT ON COLUMN character_registry.character_genomes.genetic_risk_markers_enc IS
    'TIER_2_COLUMN_ENCRYPTED: ppenc1 AEAD ciphertext sealing hereditary polygenic risk markers.';

-- 8. character_registry.character_generation_records
CREATE TABLE IF NOT EXISTS character_registry.character_generation_records (
    character_id         UUID        PRIMARY KEY REFERENCES character_registry.characters(id),
    creation_source      TEXT        NOT NULL CHECK (creation_source IN ('SYSTEM_SEED', 'GM_NPC', 'PLAYER_NEW_FAMILY', 'PLAYER_GROUP_JOIN')),
    seed_manifest_key    TEXT,
    generated_by_user_id UUID,
    target_group_id      UUID,
    reference_sim_date   DATE        NOT NULL,
    initial_age_years    REAL        NOT NULL CHECK (initial_age_years >= 0),
    generation_params_enc BYTEA      NOT NULL,
    prng_seed_enc        BYTEA       NOT NULL,
    service_version      TEXT        NOT NULL,
    created_at           TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_character_generation_records_seed_manifest
    ON character_registry.character_generation_records (seed_manifest_key)
    WHERE seed_manifest_key IS NOT NULL;

CREATE INDEX IF NOT EXISTS idx_character_generation_records_user
    ON character_registry.character_generation_records (generated_by_user_id, created_at DESC);

DROP TRIGGER IF EXISTS trg_character_generation_records_immutable ON character_registry.character_generation_records;
CREATE TRIGGER trg_character_generation_records_immutable
    BEFORE UPDATE OR DELETE ON character_registry.character_generation_records
    FOR EACH ROW
    EXECUTE FUNCTION character_registry.fn_reject_immutable_mutation();

COMMENT ON TABLE character_registry.character_generation_records IS
    'Immutable provenance and seeded PRNG audit records for parentless founder characters (ADR-0017).';

-- 9. character_registry.character_health_profiles
CREATE TABLE IF NOT EXISTS character_registry.character_health_profiles (
    character_id                  UUID        PRIMARY KEY REFERENCES character_registry.characters(id),
    heart_health                  TEXT        NOT NULL CHECK (heart_health IN ('ILL', 'HEALTHY_NOT_SPORTY', 'HEALTHY_NORMAL', 'HEALTHY_SPORTY')),
    waking_heart_rate_bpm         REAL        NOT NULL CHECK (waking_heart_rate_bpm BETWEEN 30 AND 220),
    muscle_condition              TEXT        NOT NULL CHECK (muscle_condition IN ('WEAK', 'NORMAL', 'SPORTY', 'BODY_BUILDER')),
    blood_pressure_systolic_mmhg  SMALLINT    NOT NULL CHECK (blood_pressure_systolic_mmhg BETWEEN 50 AND 260),
    blood_pressure_diastolic_mmhg SMALLINT    NOT NULL CHECK (blood_pressure_diastolic_mmhg BETWEEN 30 AND 160),
    respiratory_health            TEXT        NOT NULL CHECK (respiratory_health IN ('IMPAIRED', 'BELOW_AVERAGE', 'NORMAL', 'ATHLETIC')),
    vo2_max_ml_kg_min             REAL        NOT NULL CHECK (vo2_max_ml_kg_min BETWEEN 10 AND 95),
    metabolic_health              TEXT        NOT NULL CHECK (metabolic_health IN ('IMPAIRED', 'BORDERLINE', 'NORMAL', 'OPTIMAL')),
    immune_health                 TEXT        NOT NULL CHECK (immune_health IN ('COMPROMISED', 'BELOW_AVERAGE', 'NORMAL', 'ROBUST')),
    sleep_recovery_quality        TEXT        NOT NULL CHECK (sleep_recovery_quality IN ('POOR', 'FAIR', 'GOOD', 'OPTIMAL')),
    stress_level                  TEXT        NOT NULL CHECK (stress_level IN ('LOW', 'MODERATE', 'ELEVATED', 'HIGH')),
    rp_lifestyle_profile_enc      BYTEA       NOT NULL,
    updated_at_sim                TIMESTAMPTZ NOT NULL,
    CHECK (blood_pressure_systolic_mmhg > blood_pressure_diastolic_mmhg)
);

COMMENT ON TABLE character_registry.character_health_profiles IS
    'Current frontier cache for all 9 physiological health indicators synchronized atomically with character_attribute_history.';

-- 10. character_registry.character_intercourse_profiles
CREATE TABLE IF NOT EXISTS character_registry.character_intercourse_profiles (
    character_id               UUID        PRIMARY KEY REFERENCES character_registry.characters(id),
    fertility_score            REAL        NOT NULL CHECK (fertility_score BETWEEN 0 AND 100),
    libido_score               REAL        NOT NULL CHECK (libido_score BETWEEN 0 AND 100),
    intercourse_stamina        REAL        NOT NULL CHECK (intercourse_stamina BETWEEN 0 AND 100),
    desire_points_max          SMALLINT    NOT NULL CHECK (desire_points_max = 0 OR desire_points_max BETWEEN 6 AND 60),
    desire_points_current      SMALLINT    NOT NULL CHECK (desire_points_current >= 0 AND desire_points_current <= desire_points_max),
    desire_genetic_temperament REAL        NOT NULL CHECK (desire_genetic_temperament BETWEEN 0.80 AND 1.20),
    last_desire_updated_at_sim TIMESTAMPTZ NOT NULL,
    desire_curve_version       TEXT        NOT NULL,
    updated_at_sim             TIMESTAMPTZ NOT NULL
);

CREATE OR REPLACE FUNCTION character_registry.fn_intercourse_seal_temperament()
RETURNS TRIGGER
LANGUAGE plpgsql
SET search_path = character_registry, pg_catalog
AS $$
BEGIN
    IF OLD.desire_genetic_temperament IS DISTINCT FROM NEW.desire_genetic_temperament THEN
        RAISE EXCEPTION 'desire_genetic_temperament is permanently immutable after creation'
            USING ERRCODE = 'check_violation';
    END IF;
    RETURN NEW;
END
$$;

DROP TRIGGER IF EXISTS trg_intercourse_seal_temperament ON character_registry.character_intercourse_profiles;
CREATE TRIGGER trg_intercourse_seal_temperament
    BEFORE UPDATE ON character_registry.character_intercourse_profiles
    FOR EACH ROW
    EXECUTE FUNCTION character_registry.fn_intercourse_seal_temperament();

COMMENT ON TABLE character_registry.character_intercourse_profiles IS
    'Universal intercourse readiness and Desire Points checkpoint profile (ADR-0020).';

-- 11. character_registry.character_female_reproductive_profiles
CREATE TABLE IF NOT EXISTS character_registry.character_female_reproductive_profiles (
    character_id               UUID        PRIMARY KEY REFERENCES character_registry.characters(id),
    rh_sensitized              BOOLEAN     NOT NULL DEFAULT false,
    date_of_first_menstruation DATE,
    date_of_first_ovulation    DATE,
    climacterium_state         TEXT        NOT NULL CHECK (climacterium_state IN ('PRE_MENARCHE', 'REPRODUCTIVE', 'PERIMENOPAUSAL', 'CLIMACTERIC')),
    climacterium_date          DATE,
    vaginismus                 BOOLEAN     NOT NULL DEFAULT false,
    lubrication_quality        REAL        NOT NULL CHECK (lubrication_quality BETWEEN 0 AND 100),
    updated_at_sim             TIMESTAMPTZ NOT NULL
);

CREATE OR REPLACE FUNCTION character_registry.fn_female_repro_enforce()
RETURNS TRIGGER
LANGUAGE plpgsql
SET search_path = character_registry, pg_catalog
AS $$
DECLARE
    v_gender TEXT;
BEGIN
    IF TG_OP = 'INSERT' THEN
        SELECT gender INTO v_gender FROM character_registry.characters WHERE id = NEW.character_id;
        IF v_gender IS DISTINCT FROM 'FEMALE' THEN
            RAISE EXCEPTION 'character_female_reproductive_profiles requires FEMALE gender'
                USING ERRCODE = 'check_violation';
        END IF;
        RETURN NEW;
    END IF;

    IF OLD.rh_sensitized = true AND NEW.rh_sensitized = false THEN
        RAISE EXCEPTION 'rh_sensitized is monotonic and cannot revert from true to false'
            USING ERRCODE = 'check_violation';
    END IF;
    IF OLD.date_of_first_menstruation IS NOT NULL AND OLD.date_of_first_menstruation IS DISTINCT FROM NEW.date_of_first_menstruation THEN
        RAISE EXCEPTION 'date_of_first_menstruation is immutable once recorded'
            USING ERRCODE = 'check_violation';
    END IF;
    IF OLD.date_of_first_ovulation IS NOT NULL AND OLD.date_of_first_ovulation IS DISTINCT FROM NEW.date_of_first_ovulation THEN
        RAISE EXCEPTION 'date_of_first_ovulation is immutable once recorded'
            USING ERRCODE = 'check_violation';
    END IF;
    IF OLD.climacterium_date IS NOT NULL AND OLD.climacterium_date IS DISTINCT FROM NEW.climacterium_date THEN
        RAISE EXCEPTION 'climacterium_date is immutable once recorded'
            USING ERRCODE = 'check_violation';
    END IF;
    RETURN NEW;
END
$$;

DROP TRIGGER IF EXISTS trg_female_repro_enforce ON character_registry.character_female_reproductive_profiles;
CREATE TRIGGER trg_female_repro_enforce
    BEFORE INSERT OR UPDATE ON character_registry.character_female_reproductive_profiles
    FOR EACH ROW
    EXECUTE FUNCTION character_registry.fn_female_repro_enforce();

-- 12. character_registry.character_male_reproductive_profiles
CREATE TABLE IF NOT EXISTS character_registry.character_male_reproductive_profiles (
    character_id                UUID        PRIMARY KEY REFERENCES character_registry.characters(id),
    date_of_first_fertility     DATE,
    erection_quality            REAL        NOT NULL CHECK (erection_quality BETWEEN 0 AND 100),
    ejaculation_quality         REAL        NOT NULL CHECK (ejaculation_quality BETWEEN 0 AND 100),
    refractory_period_minutes   INT         NOT NULL CHECK (refractory_period_minutes >= 0),
    desire_refractory_until_sim TIMESTAMPTZ,
    visual_preferences_enc      BYTEA,
    updated_at_sim              TIMESTAMPTZ NOT NULL
);

CREATE OR REPLACE FUNCTION character_registry.fn_male_repro_enforce()
RETURNS TRIGGER
LANGUAGE plpgsql
SET search_path = character_registry, pg_catalog
AS $$
DECLARE
    v_gender TEXT;
BEGIN
    IF TG_OP = 'INSERT' THEN
        SELECT gender INTO v_gender FROM character_registry.characters WHERE id = NEW.character_id;
        IF v_gender IS DISTINCT FROM 'MALE' THEN
            RAISE EXCEPTION 'character_male_reproductive_profiles requires MALE gender'
                USING ERRCODE = 'check_violation';
        END IF;
        RETURN NEW;
    END IF;

    IF OLD.visual_preferences_enc IS NOT NULL AND OLD.visual_preferences_enc IS DISTINCT FROM NEW.visual_preferences_enc THEN
        RAISE EXCEPTION 'visual_preferences_enc is permanently immutable once populated (ADR-0021)'
            USING ERRCODE = 'check_violation';
    END IF;
    IF OLD.date_of_first_fertility IS NOT NULL AND OLD.date_of_first_fertility IS DISTINCT FROM NEW.date_of_first_fertility THEN
        RAISE EXCEPTION 'date_of_first_fertility is immutable once recorded'
            USING ERRCODE = 'check_violation';
    END IF;
    RETURN NEW;
END
$$;

DROP TRIGGER IF EXISTS trg_male_repro_enforce ON character_registry.character_male_reproductive_profiles;
CREATE TRIGGER trg_male_repro_enforce
    BEFORE INSERT OR UPDATE ON character_registry.character_male_reproductive_profiles
    FOR EACH ROW
    EXECUTE FUNCTION character_registry.fn_male_repro_enforce();

COMMENT ON COLUMN character_registry.character_male_reproductive_profiles.visual_preferences_enc IS
    'TIER_2_COLUMN_ENCRYPTED: ppenc1 AEAD ciphertext sealing immutable adult male breast visual preference traits (ADR-0021, ADR-0024).';

-- 13. character_registry.character_breast_profiles
CREATE TABLE IF NOT EXISTS character_registry.character_breast_profiles (
    character_id                  UUID        PRIMARY KEY REFERENCES character_registry.characters(id),
    breast_genetic_baseline       REAL        NOT NULL CHECK (breast_genetic_baseline BETWEEN 0.00 AND 1.00),
    breast_tissue_elasticity_gene REAL        NOT NULL CHECK (breast_tissue_elasticity_gene BETWEEN 0.75 AND 1.25),
    fibroglandular_density_gene   REAL        NOT NULL CHECK (fibroglandular_density_gene BETWEEN 0.00 AND 1.00),
    breast_cancer_genetic_risk_enc BYTEA      NOT NULL,
    breast_volume_ml              REAL        NOT NULL CHECK (breast_volume_ml = 0 OR breast_volume_ml BETWEEN 20 AND 2600),
    breast_size_band              TEXT        NOT NULL CHECK (breast_size_band IN (
        'PRE_PUBERTAL', 'DEVELOPING', 'VERY_SMALL', 'SMALL', 'SMALL_MEDIUM', 'MEDIUM', 'MEDIUM_LARGE', 'LARGE', 'VERY_LARGE'
    )),
    breast_age_appearance_stage   TEXT        NOT NULL CHECK (breast_age_appearance_stage IN (
        'PRE_PUBERTAL', 'ADOLESCENT_MATURING', 'YOUTHFUL_FIRM', 'MATURE_BALANCED', 'PERIMENOPAUSAL_INVOLUTING', 'POSTMENOPAUSAL_ATROPHIC'
    )),
    breast_firmness_index         SMALLINT    NOT NULL CHECK (breast_firmness_index = 0 OR breast_firmness_index BETWEEN 10 AND 98),
    pregnancy_volume_delta_ml     REAL        NOT NULL DEFAULT 0 CHECK (pregnancy_volume_delta_ml >= 0),
    breast_ache_severity          TEXT        NOT NULL DEFAULT 'NONE' CHECK (breast_ache_severity IN ('NONE', 'MILD', 'MODERATE', 'SEVERE', 'ACUTE_ENGORGEMENT')),
    breast_ache_score             SMALLINT    NOT NULL DEFAULT 0 CHECK (breast_ache_score BETWEEN 0 AND 100),
    mammary_curve_version         TEXT        NOT NULL,
    updated_at_sim                TIMESTAMPTZ NOT NULL,
    CONSTRAINT chk_breast_pre_pubertal_bidirectional CHECK (
        (breast_size_band = 'PRE_PUBERTAL'
            AND breast_volume_ml = 0
            AND breast_firmness_index = 0
            AND breast_age_appearance_stage = 'PRE_PUBERTAL'
            AND pregnancy_volume_delta_ml = 0
            AND breast_ache_score = 0
            AND breast_ache_severity = 'NONE')
        OR
        (breast_size_band <> 'PRE_PUBERTAL'
            AND breast_volume_ml >= 20
            AND breast_firmness_index >= 10
            AND breast_age_appearance_stage <> 'PRE_PUBERTAL')
    ),
    CONSTRAINT chk_breast_ache_consistency CHECK (
        (breast_ache_severity = 'NONE' AND breast_ache_score <= 9)
        OR (breast_ache_severity <> 'NONE' AND breast_ache_score >= 10)
    )
);

CREATE OR REPLACE FUNCTION character_registry.fn_breast_profile_enforce()
RETURNS TRIGGER
LANGUAGE plpgsql
SET search_path = character_registry, pg_catalog
AS $$
DECLARE
    v_gender TEXT;
BEGIN
    IF TG_OP = 'INSERT' THEN
        SELECT gender INTO v_gender FROM character_registry.characters WHERE id = NEW.character_id;
        IF v_gender IS DISTINCT FROM 'FEMALE' THEN
            RAISE EXCEPTION 'character_breast_profiles requires FEMALE gender (ADR-0021)'
                USING ERRCODE = 'check_violation';
        END IF;
        RETURN NEW;
    END IF;

    IF OLD.breast_genetic_baseline IS DISTINCT FROM NEW.breast_genetic_baseline
        OR OLD.breast_tissue_elasticity_gene IS DISTINCT FROM NEW.breast_tissue_elasticity_gene
        OR OLD.fibroglandular_density_gene IS DISTINCT FROM NEW.fibroglandular_density_gene
        OR OLD.breast_cancer_genetic_risk_enc IS DISTINCT FROM NEW.breast_cancer_genetic_risk_enc THEN
        RAISE EXCEPTION 'mammary genetic loci on character_breast_profiles are permanently immutable'
            USING ERRCODE = 'check_violation';
    END IF;
    RETURN NEW;
END
$$;

DROP TRIGGER IF EXISTS trg_breast_profile_enforce ON character_registry.character_breast_profiles;
CREATE TRIGGER trg_breast_profile_enforce
    BEFORE INSERT OR UPDATE ON character_registry.character_breast_profiles
    FOR EACH ROW
    EXECUTE FUNCTION character_registry.fn_breast_profile_enforce();

COMMENT ON TABLE character_registry.character_breast_profiles IS
    'Female-only clinical zero-nudity mammary state & sealed genetic risk index (ADR-0021); strictly isolated from portrait-renderer and RedactedLineageNode.';
COMMENT ON COLUMN character_registry.character_breast_profiles.breast_cancer_genetic_risk_enc IS
    'TIER_2_COLUMN_ENCRYPTED: ppenc1 AEAD ciphertext sealing hidden hereditary breast cancer susceptibility index [0.50..10.00].';

-- 14. character_registry.character_egg_reserves
CREATE TABLE IF NOT EXISTS character_registry.character_egg_reserves (
    character_id        UUID        PRIMARY KEY REFERENCES character_registry.characters(id),
    initial_egg_count   INT         NOT NULL CHECK (initial_egg_count >= 0),
    remaining_egg_count INT         NOT NULL CHECK (remaining_egg_count >= 0 AND remaining_egg_count <= initial_egg_count),
    sqlite_artifact_uri TEXT        NOT NULL UNIQUE,
    artifact_dek_wrapped BYTEA      NOT NULL,
    archive_tier        TEXT        NOT NULL DEFAULT 'HOT' CHECK (archive_tier IN ('HOT', 'COOL', 'ARCHIVE')),
    created_at_sim      TIMESTAMPTZ NOT NULL,
    updated_at          TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE OR REPLACE FUNCTION character_registry.fn_egg_reserve_enforce()
RETURNS TRIGGER
LANGUAGE plpgsql
SET search_path = character_registry, pg_catalog
AS $$
DECLARE
    v_gender TEXT;
BEGIN
    SELECT gender INTO v_gender FROM character_registry.characters WHERE id = NEW.character_id;
    IF v_gender IS DISTINCT FROM 'FEMALE' THEN
        RAISE EXCEPTION 'character_egg_reserves requires FEMALE gender'
            USING ERRCODE = 'check_violation';
    END IF;
    RETURN NEW;
END
$$;

DROP TRIGGER IF EXISTS trg_egg_reserve_insert ON character_registry.character_egg_reserves;
CREATE TRIGGER trg_egg_reserve_insert
    BEFORE INSERT ON character_registry.character_egg_reserves
    FOR EACH ROW
    EXECUTE FUNCTION character_registry.fn_egg_reserve_enforce();

DROP TRIGGER IF EXISTS trg_egg_reserve_forbid_delete ON character_registry.character_egg_reserves;
CREATE TRIGGER trg_egg_reserve_forbid_delete
    BEFORE DELETE ON character_registry.character_egg_reserves
    FOR EACH ROW
    EXECUTE FUNCTION character_registry.fn_reject_immutable_mutation();

COMMENT ON COLUMN character_registry.character_egg_reserves.artifact_dek_wrapped IS
    'TIER_2_COLUMN_ENCRYPTED: Per-female unique 256-bit SQLite DEK wrapped with SQLITE_GAMETES_KEK_FILE via hpke.MLKEM1024P384() (ADR-0024).';

-- 15. character_registry.character_medical_drugs
CREATE TABLE IF NOT EXISTS character_registry.character_medical_drugs (
    id                 UUID        PRIMARY KEY DEFAULT uuidv7(),
    character_id       UUID        NOT NULL REFERENCES character_registry.characters(id),
    drug_code          TEXT        NOT NULL REFERENCES character_registry.medical_drug_catalog(drug_code),
    is_active          BOOLEAN     NOT NULL,
    started_at_sim     TIMESTAMPTZ NOT NULL,
    stopped_at_sim     TIMESTAMPTZ,
    updated_by_user_id UUID        NOT NULL,
    updated_at_sim     TIMESTAMPTZ NOT NULL,
    CHECK (
        (is_active = true AND stopped_at_sim IS NULL)
        OR (is_active = false AND stopped_at_sim IS NOT NULL AND stopped_at_sim >= started_at_sim)
    )
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_character_medical_drugs_active
    ON character_registry.character_medical_drugs (character_id, drug_code)
    WHERE is_active = true;

CREATE INDEX IF NOT EXISTS idx_character_medical_drugs_history
    ON character_registry.character_medical_drugs (character_id, started_at_sim DESC);

CREATE OR REPLACE FUNCTION character_registry.fn_medical_drugs_gender_check()
RETURNS TRIGGER
LANGUAGE plpgsql
SET search_path = character_registry, pg_catalog
AS $$
DECLARE
    v_gender          TEXT;
    v_eligible_gender TEXT;
BEGIN
    SELECT gender INTO v_gender FROM character_registry.characters WHERE id = NEW.character_id;
    SELECT eligible_gender INTO v_eligible_gender FROM character_registry.medical_drug_catalog WHERE drug_code = NEW.drug_code;
    IF v_eligible_gender IS NULL THEN
        RAISE EXCEPTION 'unknown medical drug code %', NEW.drug_code
            USING ERRCODE = 'foreign_key_violation';
    END IF;
    IF v_eligible_gender <> 'ALL' AND v_gender IS DISTINCT FROM v_eligible_gender THEN
        RAISE EXCEPTION 'drug % requires gender % (character gender is %)', NEW.drug_code, v_eligible_gender, v_gender
            USING ERRCODE = 'check_violation';
    END IF;
    RETURN NEW;
END
$$;

DROP TRIGGER IF EXISTS trg_medical_drugs_gender_check ON character_registry.character_medical_drugs;
CREATE TRIGGER trg_medical_drugs_gender_check
    BEFORE INSERT ON character_registry.character_medical_drugs
    FOR EACH ROW
    EXECUTE FUNCTION character_registry.fn_medical_drugs_gender_check();

-- 16. character_registry.menstruation_cycles
CREATE TABLE IF NOT EXISTS character_registry.menstruation_cycles (
    id                    UUID        PRIMARY KEY DEFAULT uuidv7(),
    character_id          UUID        NOT NULL REFERENCES character_registry.characters(id),
    start_date            DATE        NOT NULL,
    end_date              DATE        NOT NULL CHECK (end_date >= start_date),
    ovulation_date        DATE,
    ovulated_egg_cell_id  BIGINT,
    cycle_source          TEXT        NOT NULL DEFAULT 'NATURAL' CHECK (cycle_source IN ('NATURAL', 'PILL_WITHDRAWAL', 'PILL_BREAKTHROUGH')),
    service_version       TEXT        NOT NULL,
    created_at            TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_menstruation_cycles_char_start
    ON character_registry.menstruation_cycles (character_id, start_date DESC);

CREATE OR REPLACE FUNCTION character_registry.fn_menstruation_cycles_female_check()
RETURNS TRIGGER
LANGUAGE plpgsql
SET search_path = character_registry, pg_catalog
AS $$
DECLARE
    v_gender TEXT;
BEGIN
    SELECT gender INTO v_gender FROM character_registry.characters WHERE id = NEW.character_id;
    IF v_gender IS DISTINCT FROM 'FEMALE' THEN
        RAISE EXCEPTION 'menstruation_cycles requires FEMALE gender'
            USING ERRCODE = 'check_violation';
    END IF;
    RETURN NEW;
END
$$;

DROP TRIGGER IF EXISTS trg_menstruation_cycles_female_check ON character_registry.menstruation_cycles;
CREATE TRIGGER trg_menstruation_cycles_female_check
    BEFORE INSERT ON character_registry.menstruation_cycles
    FOR EACH ROW
    EXECUTE FUNCTION character_registry.fn_menstruation_cycles_female_check();

DROP TRIGGER IF EXISTS trg_menstruation_cycles_forbid_delete ON character_registry.menstruation_cycles;
CREATE TRIGGER trg_menstruation_cycles_forbid_delete
    BEFORE DELETE ON character_registry.menstruation_cycles
    FOR EACH ROW
    EXECUTE FUNCTION character_registry.fn_reject_immutable_mutation();

-- 17. character_registry.group_character_participations
CREATE TABLE IF NOT EXISTS character_registry.group_character_participations (
    id                   UUID        PRIMARY KEY DEFAULT uuidv7(),
    group_id             UUID        NOT NULL,
    character_id         UUID        NOT NULL REFERENCES character_registry.characters(id),
    participation_role   TEXT        NOT NULL CHECK (participation_role IN ('PLAYER_CHARACTER', 'NPC')),
    simulation_mode      TEXT        NOT NULL CHECK (simulation_mode IN ('LIVE_PRIMARY', 'REPLAY_IMMUTABLE')),
    activated_by_user_id UUID,
    entry_sim_date       TIMESTAMPTZ NOT NULL,
    exit_sim_date        TIMESTAMPTZ,
    status               TEXT        NOT NULL CHECK (status IN ('ACTIVE', 'DEPARTED', 'ENDED')),
    created_at           TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK (
        (status = 'ACTIVE' AND exit_sim_date IS NULL)
        OR (status <> 'ACTIVE' AND exit_sim_date IS NOT NULL AND exit_sim_date >= entry_sim_date)
    )
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_group_char_part_single_live_primary
    ON character_registry.group_character_participations (character_id)
    WHERE simulation_mode = 'LIVE_PRIMARY' AND status = 'ACTIVE';

CREATE UNIQUE INDEX IF NOT EXISTS idx_group_char_part_single_active_per_group
    ON character_registry.group_character_participations (group_id, character_id)
    WHERE status = 'ACTIVE';

CREATE INDEX IF NOT EXISTS idx_group_char_part_timeline
    ON character_registry.group_character_participations (character_id, entry_sim_date, exit_sim_date);

CREATE INDEX IF NOT EXISTS idx_group_char_part_group_status
    ON character_registry.group_character_participations (group_id, status);

-- 18. character_registry.group_desire_checkpoints
CREATE TABLE IF NOT EXISTS character_registry.group_desire_checkpoints (
    id                          UUID        PRIMARY KEY DEFAULT uuidv7(),
    group_id                    UUID        NOT NULL,
    character_id                UUID        NOT NULL REFERENCES character_registry.characters(id),
    desire_points_current       SMALLINT    NOT NULL CHECK (desire_points_current BETWEEN 0 AND 60),
    desire_refractory_until_sim TIMESTAMPTZ,
    last_desire_event_at_sim    TIMESTAMPTZ NOT NULL,
    consecutive_encounter_count SMALLINT    NOT NULL DEFAULT 0 CHECK (consecutive_encounter_count >= 0),
    updated_at                  TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (group_id, character_id)
);

-- 19. character_registry.ownership_agreements
CREATE TABLE IF NOT EXISTS character_registry.ownership_agreements (
    id                     UUID        PRIMARY KEY DEFAULT uuidv7(),
    character_id           UUID        NOT NULL REFERENCES character_registry.characters(id),
    mother_player_id       UUID,
    father_player_id       UUID,
    proposed_owner_user_id UUID        NOT NULL,
    mother_accepted_at     TIMESTAMPTZ,
    father_accepted_at     TIMESTAMPTZ,
    gm_approved_by_user_id UUID,
    status                 TEXT        NOT NULL CHECK (status IN ('PENDING', 'AGREED', 'REJECTED', 'CLOSED_PRENATAL_LOSS')),
    agreed_at              TIMESTAMPTZ,
    created_at             TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK (proposed_owner_user_id = mother_player_id OR proposed_owner_user_id = father_player_id)
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_ownership_agreements_single_pending
    ON character_registry.ownership_agreements (character_id)
    WHERE status = 'PENDING';

CREATE INDEX IF NOT EXISTS idx_ownership_agreements_proposer_status
    ON character_registry.ownership_agreements (proposed_owner_user_id, status);

-- 20. character_registry.npc_ownership_claims
CREATE TABLE IF NOT EXISTS character_registry.npc_ownership_claims (
    id                      UUID        PRIMARY KEY DEFAULT uuidv7(),
    character_id            UUID        NOT NULL REFERENCES character_registry.characters(id),
    claiming_user_id        UUID        NOT NULL,
    target_group_id         UUID        NOT NULL,
    reference_sim_date      DATE        NOT NULL,
    previous_creation_source TEXT       NOT NULL CHECK (previous_creation_source IN ('SYSTEM_SEED', 'GM_NPC', 'CONCEPTION')),
    approved_by_gm_id       UUID,
    status                  TEXT        NOT NULL CHECK (status IN ('CLAIMED', 'PENDING_GM_APPROVAL', 'REJECTED')),
    claimed_at              TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_npc_ownership_claims_char
    ON character_registry.npc_ownership_claims (character_id, claimed_at DESC);

CREATE INDEX IF NOT EXISTS idx_npc_ownership_claims_user_group
    ON character_registry.npc_ownership_claims (claiming_user_id, target_group_id);

-- 21. character_registry.character_transfers
CREATE TABLE IF NOT EXISTS character_registry.character_transfers (
    id                            UUID        PRIMARY KEY DEFAULT uuidv7(),
    character_id                  UUID        NOT NULL REFERENCES character_registry.characters(id),
    transfer_type                 TEXT        NOT NULL CHECK (transfer_type IN ('REQUEST', 'GIFT')),
    transfer_scope                TEXT        NOT NULL CHECK (transfer_scope IN ('IN_GROUP', 'OUTSIDE_GROUP')),
    group_id                      UUID,
    from_user_id                  UUID        NOT NULL,
    to_user_id                    UUID        NOT NULL,
    initiator_user_id             UUID        NOT NULL,
    status                        TEXT        NOT NULL CHECK (status IN ('PENDING', 'COMPLETED', 'REVERTED', 'DECLINED', 'CANCELLED', 'EXPIRED')),
    cancellation_reason           TEXT        CHECK (cancellation_reason IS NULL OR cancellation_reason IN (
        'INITIATOR_WITHDRAWN', 'GROUP_ENDED', 'CONTEXT_CHANGED', 'USER_INACTIVE', 'GM_REVERSAL_SUPERSEDED'
    )),
    from_user_accepted_at         TIMESTAMPTZ,
    to_user_accepted_at           TIMESTAMPTZ,
    prolongation_count            SMALLINT    NOT NULL DEFAULT 0 CHECK (prolongation_count BETWEEN 0 AND 3),
    last_prolonged_at             TIMESTAMPTZ,
    expires_at                    TIMESTAMPTZ NOT NULL,
    completed_at                  TIMESTAMPTZ,
    is_reversible                 BOOLEAN     NOT NULL DEFAULT false,
    irreversible_at               TIMESTAMPTZ,
    reverted_by_gm_id             UUID,
    reverted_at                   TIMESTAMPTZ,
    reversion_reason_enc          BYTEA,
    note_enc                      BYTEA,
    prior_group_seat_snapshot_enc BYTEA,
    service_version               TEXT        NOT NULL,
    created_at                    TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK (from_user_id <> to_user_id),
    CHECK ((transfer_type = 'GIFT' AND initiator_user_id = from_user_id) OR (transfer_type = 'REQUEST' AND initiator_user_id = to_user_id)),
    CHECK ((transfer_scope = 'IN_GROUP' AND group_id IS NOT NULL) OR (transfer_scope = 'OUTSIDE_GROUP' AND group_id IS NULL AND is_reversible = false)),
    CHECK (expires_at > created_at AND expires_at <= created_at + (INTERVAL '7 days' * (1 + prolongation_count))),
    CHECK ((prolongation_count = 0 AND last_prolonged_at IS NULL) OR (prolongation_count > 0 AND last_prolonged_at IS NOT NULL)),
    CHECK ((status = 'CANCELLED') = (cancellation_reason IS NOT NULL)),
    CHECK (status NOT IN ('COMPLETED', 'REVERTED') OR (from_user_accepted_at IS NOT NULL AND to_user_accepted_at IS NOT NULL AND completed_at IS NOT NULL)),
    CHECK (NOT (status = 'COMPLETED' AND is_reversible = false) OR irreversible_at IS NOT NULL),
    CHECK (status <> 'REVERTED' OR (reverted_by_gm_id IS NOT NULL AND reverted_at IS NOT NULL AND reversion_reason_enc IS NOT NULL))
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_character_transfers_single_pending
    ON character_registry.character_transfers (character_id)
    WHERE status = 'PENDING';

CREATE INDEX IF NOT EXISTS idx_character_transfers_to_user
    ON character_registry.character_transfers (to_user_id, status, expires_at);

CREATE INDEX IF NOT EXISTS idx_character_transfers_from_user
    ON character_registry.character_transfers (from_user_id, status, expires_at);

CREATE INDEX IF NOT EXISTS idx_character_transfers_group
    ON character_registry.character_transfers (group_id, status, completed_at DESC)
    WHERE group_id IS NOT NULL;

CREATE OR REPLACE FUNCTION character_registry.fn_character_transfers_seal_update()
RETURNS TRIGGER
LANGUAGE plpgsql
SET search_path = character_registry, pg_catalog
AS $$
BEGIN
    IF OLD.status IN ('REVERTED', 'DECLINED', 'CANCELLED', 'EXPIRED') THEN
        RAISE EXCEPTION 'terminal transfer % (%) is permanently immutable', OLD.id, OLD.status
            USING ERRCODE = 'check_violation';
    END IF;

    IF OLD.status = 'COMPLETED' THEN
        IF OLD.is_reversible = false OR OLD.irreversible_at IS NOT NULL THEN
            RAISE EXCEPTION 'sealed irreversible transfer % cannot be modified or reverted', OLD.id
                USING ERRCODE = 'check_violation';
        END IF;
        IF NEW.is_reversible = true THEN
            RAISE EXCEPTION 'transfer % is_reversible cannot remain or flip true on completion mutation', OLD.id
                USING ERRCODE = 'check_violation';
        END IF;
        IF NEW.status NOT IN ('COMPLETED', 'REVERTED') THEN
            RAISE EXCEPTION 'invalid transition from COMPLETED to % on transfer %', NEW.status, OLD.id
                USING ERRCODE = 'check_violation';
        END IF;
        IF OLD.id IS DISTINCT FROM NEW.id
            OR OLD.character_id IS DISTINCT FROM NEW.character_id
            OR OLD.transfer_type IS DISTINCT FROM NEW.transfer_type
            OR OLD.transfer_scope IS DISTINCT FROM NEW.transfer_scope
            OR OLD.group_id IS DISTINCT FROM NEW.group_id
            OR OLD.from_user_id IS DISTINCT FROM NEW.from_user_id
            OR OLD.to_user_id IS DISTINCT FROM NEW.to_user_id
            OR OLD.initiator_user_id IS DISTINCT FROM NEW.initiator_user_id
            OR OLD.from_user_accepted_at IS DISTINCT FROM NEW.from_user_accepted_at
            OR OLD.to_user_accepted_at IS DISTINCT FROM NEW.to_user_accepted_at
            OR OLD.completed_at IS DISTINCT FROM NEW.completed_at
            OR OLD.created_at IS DISTINCT FROM NEW.created_at THEN
            RAISE EXCEPTION 'immutable transfer provenance cannot change after completion'
                USING ERRCODE = 'check_violation';
        END IF;
    END IF;

    RETURN NEW;
END
$$;

DROP TRIGGER IF EXISTS trg_character_transfers_seal_update ON character_registry.character_transfers;
CREATE TRIGGER trg_character_transfers_seal_update
    BEFORE UPDATE ON character_registry.character_transfers
    FOR EACH ROW
    EXECUTE FUNCTION character_registry.fn_character_transfers_seal_update();

DROP TRIGGER IF EXISTS trg_character_transfers_forbid_delete ON character_registry.character_transfers;
CREATE TRIGGER trg_character_transfers_forbid_delete
    BEFORE DELETE ON character_registry.character_transfers
    FOR EACH ROW
    EXECUTE FUNCTION character_registry.fn_reject_immutable_mutation();

-- 22. character_registry.weight_adjustments
CREATE TABLE IF NOT EXISTS character_registry.weight_adjustments (
    id                 UUID        PRIMARY KEY DEFAULT uuidv7(),
    character_id       UUID        NOT NULL REFERENCES character_registry.characters(id),
    group_id           UUID        NOT NULL,
    adjusted_by_gm_id  UUID        NOT NULL,
    previous_weight_kg REAL        NOT NULL CHECK (previous_weight_kg > 0),
    new_weight_kg      REAL        NOT NULL CHECK (new_weight_kg > 0),
    reason_enc         BYTEA       NOT NULL,
    adjusted_at_sim    TIMESTAMPTZ NOT NULL,
    recorded_at        TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_weight_adjustments_char_sim
    ON character_registry.weight_adjustments (character_id, adjusted_at_sim DESC);

DROP TRIGGER IF EXISTS trg_weight_adjustments_immutable ON character_registry.weight_adjustments;
CREATE TRIGGER trg_weight_adjustments_immutable
    BEFORE UPDATE OR DELETE ON character_registry.weight_adjustments
    FOR EACH ROW
    EXECUTE FUNCTION character_registry.fn_reject_immutable_mutation();

-- 23. character_registry.health_adjustments
CREATE TABLE IF NOT EXISTS character_registry.health_adjustments (
    id                  UUID        PRIMARY KEY DEFAULT uuidv7(),
    character_id        UUID        NOT NULL REFERENCES character_registry.characters(id),
    group_id            UUID        NOT NULL,
    adjusted_by_user_id UUID        NOT NULL,
    actor_role          TEXT        NOT NULL CHECK (actor_role IN ('PLAYER', 'GAME_MASTER')),
    indicator_code      TEXT        NOT NULL,
    previous_value_enc  BYTEA       NOT NULL,
    new_value_enc       BYTEA       NOT NULL,
    reason_enc          BYTEA       NOT NULL,
    adjusted_at_sim     TIMESTAMPTZ NOT NULL,
    recorded_at         TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_health_adjustments_char_sim
    ON character_registry.health_adjustments (character_id, adjusted_at_sim DESC);

DROP TRIGGER IF EXISTS trg_health_adjustments_immutable ON character_registry.health_adjustments;
CREATE TRIGGER trg_health_adjustments_immutable
    BEFORE UPDATE OR DELETE ON character_registry.health_adjustments
    FOR EACH ROW
    EXECUTE FUNCTION character_registry.fn_reject_immutable_mutation();

-- 24. character_registry.partner_bonds
CREATE TABLE IF NOT EXISTS character_registry.partner_bonds (
    id                 UUID        PRIMARY KEY DEFAULT uuidv7(),
    group_id           UUID        NOT NULL,
    character_a_id     UUID        NOT NULL REFERENCES character_registry.characters(id),
    character_b_id     UUID        NOT NULL REFERENCES character_registry.characters(id),
    bond_type          TEXT        NOT NULL CHECK (bond_type IN ('ACQUAINTANCE', 'PARTNER', 'SPOUSE', 'CO_PARENT')),
    synchrony_score    REAL        NOT NULL CHECK (synchrony_score BETWEEN 0 AND 100),
    established_at_sim TIMESTAMPTZ NOT NULL,
    updated_at_sim     TIMESTAMPTZ NOT NULL,
    CHECK (character_a_id < character_b_id),
    UNIQUE (group_id, character_a_id, character_b_id)
);

CREATE INDEX IF NOT EXISTS idx_partner_bonds_group_b
    ON character_registry.partner_bonds (group_id, character_b_id);

-- 25. character_registry.lifecycle_events
CREATE TABLE IF NOT EXISTS character_registry.lifecycle_events (
    id              UUID        PRIMARY KEY DEFAULT uuidv7(),
    character_id    UUID        NOT NULL REFERENCES character_registry.characters(id),
    group_id        UUID,
    event_type      TEXT        NOT NULL,
    occurred_at_sim TIMESTAMPTZ NOT NULL,
    payload_enc     BYTEA       NOT NULL,
    service_version TEXT        NOT NULL,
    recorded_at     TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_lifecycle_events_char_sim
    ON character_registry.lifecycle_events (character_id, occurred_at_sim DESC);

DROP TRIGGER IF EXISTS trg_lifecycle_events_immutable ON character_registry.lifecycle_events;
CREATE TRIGGER trg_lifecycle_events_immutable
    BEFORE UPDATE OR DELETE ON character_registry.lifecycle_events
    FOR EACH ROW
    EXECUTE FUNCTION character_registry.fn_reject_immutable_mutation();

-- 26. character_registry.roleplay_events
CREATE TABLE IF NOT EXISTS character_registry.roleplay_events (
    id                   UUID        PRIMARY KEY DEFAULT uuidv7(),
    group_id             UUID        NOT NULL,
    initiated_by_user_id UUID        NOT NULL,
    actor_role           TEXT        NOT NULL CHECK (actor_role IN ('GAME_MASTER', 'PLAYER')),
    event_type           TEXT        NOT NULL CHECK (event_type IN (
        'ACCIDENTAL_PREMATURE_EJACULATION', 'BROKEN_CONDOM', 'FORGOTTEN_CONTRACEPTION_PILL',
        'FEMALE_ORGASM', 'EMERGENCY_CONTRACEPTION', 'OVULATION_SHIFT', 'HYPEROVULATION_EVENT',
        'POST_COITAL_REST_MODIFIER', 'TIMED_FERTILE_WINDOW_ENCOUNTER', 'ACUTE_LIFE_EVENT',
        'CLINICAL_SUPPORT_EVENT', 'ENVIRONMENTAL_SEASON_EVENT'
    )),
    primary_character_id UUID        NOT NULL REFERENCES character_registry.characters(id),
    partner_character_id UUID        REFERENCES character_registry.characters(id),
    orgasm_type          TEXT        CHECK (orgasm_type IS NULL OR orgasm_type IN ('CLITORAL', 'VAGINAL')),
    simulation_triggered BOOLEAN     NOT NULL DEFAULT false,
    encounter_protection TEXT        NOT NULL DEFAULT 'NONE' CHECK (encounter_protection IN ('NONE', 'CONDOM', 'WITHDRAWAL', 'CONTRACEPTION_PILL', 'DUAL_METHOD')),
    event_params_enc     BYTEA       NOT NULL,
    roll_outcome_enc     BYTEA       NOT NULL,
    visibility           TEXT        NOT NULL CHECK (visibility IN ('GROUP_PUBLIC', 'PARTICIPANTS_ONLY', 'GM_SECRET')),
    reason_enc           BYTEA       NOT NULL,
    occurred_at_sim      TIMESTAMPTZ NOT NULL,
    prng_seed_enc        BYTEA       NOT NULL,
    service_version      TEXT        NOT NULL,
    created_at           TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK (partner_character_id IS NULL OR partner_character_id <> primary_character_id),
    CHECK ((event_type = 'FEMALE_ORGASM' AND actor_role = 'GAME_MASTER' AND orgasm_type IS NOT NULL) OR (event_type <> 'FEMALE_ORGASM' AND orgasm_type IS NULL)),
    CHECK (NOT simulation_triggered OR (actor_role = 'GAME_MASTER' AND partner_character_id IS NOT NULL))
);

CREATE INDEX IF NOT EXISTS idx_roleplay_events_group_sim
    ON character_registry.roleplay_events (group_id, occurred_at_sim DESC);

CREATE INDEX IF NOT EXISTS idx_roleplay_events_char_sim
    ON character_registry.roleplay_events (primary_character_id, occurred_at_sim DESC);

DROP TRIGGER IF EXISTS trg_roleplay_events_immutable ON character_registry.roleplay_events;
CREATE TRIGGER trg_roleplay_events_immutable
    BEFORE UPDATE OR DELETE ON character_registry.roleplay_events
    FOR EACH ROW
    EXECUTE FUNCTION character_registry.fn_reject_immutable_mutation();

-- =============================================================================
-- LEVEL 2 — Strict 2-Character Simulation Runs
-- =============================================================================

-- 27. character_registry.simulation_runs
CREATE TABLE IF NOT EXISTS character_registry.simulation_runs (
    id                   UUID        PRIMARY KEY DEFAULT uuidv7(),
    scope                TEXT        NOT NULL CHECK (scope IN ('GROUP', 'PLAYER_STANDALONE')),
    group_id             UUID,
    initiated_by_user_id UUID        NOT NULL,
    actor_role           TEXT        NOT NULL CHECK (actor_role IN ('GAME_MASTER', 'PLAYER')),
    male_character_id    UUID        NOT NULL REFERENCES character_registry.characters(id),
    female_character_id  UUID        NOT NULL REFERENCES character_registry.characters(id),
    simulated_at_sim     TIMESTAMPTZ NOT NULL,
    roleplay_event_id    UUID        REFERENCES character_registry.roleplay_events(id),
    outcome              TEXT        NOT NULL CHECK (outcome IN ('NO_CONCEPTION', 'CONCEIVED', 'REJECTED_PRECONDITION')),
    prng_seed_enc        BYTEA       NOT NULL,
    service_version      TEXT        NOT NULL,
    created_at           TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK (male_character_id <> female_character_id),
    CHECK (
        (scope = 'GROUP' AND group_id IS NOT NULL AND actor_role = 'GAME_MASTER')
        OR (scope = 'PLAYER_STANDALONE' AND group_id IS NULL AND actor_role = 'PLAYER' AND roleplay_event_id IS NULL)
    )
);

CREATE INDEX IF NOT EXISTS idx_simulation_runs_male_sim
    ON character_registry.simulation_runs (male_character_id, simulated_at_sim DESC);

CREATE INDEX IF NOT EXISTS idx_simulation_runs_female_sim
    ON character_registry.simulation_runs (female_character_id, simulated_at_sim DESC);

CREATE INDEX IF NOT EXISTS idx_simulation_runs_group_sim
    ON character_registry.simulation_runs (group_id, simulated_at_sim DESC)
    WHERE group_id IS NOT NULL;

CREATE OR REPLACE FUNCTION character_registry.fn_simulation_runs_pair_gender_check()
RETURNS TRIGGER
LANGUAGE plpgsql
SET search_path = character_registry, pg_catalog
AS $$
DECLARE
    v_male_gender   TEXT;
    v_female_gender TEXT;
BEGIN
    SELECT gender INTO v_male_gender FROM character_registry.characters WHERE id = NEW.male_character_id;
    SELECT gender INTO v_female_gender FROM character_registry.characters WHERE id = NEW.female_character_id;
    IF v_male_gender IS DISTINCT FROM 'MALE' OR v_female_gender IS DISTINCT FROM 'FEMALE' THEN
        RAISE EXCEPTION 'simulation_runs strictly requires 1 MALE and 1 FEMALE character (Concept §2.10)'
            USING ERRCODE = 'check_violation';
    END IF;
    RETURN NEW;
END
$$;

DROP TRIGGER IF EXISTS trg_simulation_runs_pair_gender_check ON character_registry.simulation_runs;
CREATE TRIGGER trg_simulation_runs_pair_gender_check
    BEFORE INSERT ON character_registry.simulation_runs
    FOR EACH ROW
    EXECUTE FUNCTION character_registry.fn_simulation_runs_pair_gender_check();

DROP TRIGGER IF EXISTS trg_simulation_runs_forbid_delete ON character_registry.simulation_runs;
CREATE TRIGGER trg_simulation_runs_forbid_delete
    BEFORE DELETE ON character_registry.simulation_runs
    FOR EACH ROW
    EXECUTE FUNCTION character_registry.fn_reject_immutable_mutation();

-- =============================================================================
-- LEVEL 3 — Ejaculation Cohorts & Pregnancies (btree_gist Twin Exclusion)
-- =============================================================================

-- 28. character_registry.ejaculation_records
CREATE TABLE IF NOT EXISTS character_registry.ejaculation_records (
    id                   UUID        PRIMARY KEY DEFAULT uuidv7(),
    father_id            UUID        NOT NULL REFERENCES character_registry.characters(id),
    simulation_run_id    UUID        NOT NULL REFERENCES character_registry.simulation_runs(id),
    trigger_context      TEXT        NOT NULL CHECK (trigger_context IN (
        'STANDARD', 'PLAYER_STANDALONE', 'ACCIDENTAL_PREMATURE', 'BROKEN_CONDOM', 'FORGOTTEN_PILL', 'TIMED_ENCOUNTER'
    )),
    occurred_at_sim      TIMESTAMPTZ NOT NULL,
    sperm_count          INT         NOT NULL CHECK (sperm_count >= 0),
    erection_quality     REAL        NOT NULL CHECK (erection_quality BETWEEN 0 AND 100),
    ejaculation_quality  REAL        NOT NULL CHECK (ejaculation_quality BETWEEN 0 AND 100),
    quality_factor       REAL        NOT NULL CHECK (quality_factor BETWEEN 0 AND 1),
    desire_points_before SMALLINT    NOT NULL CHECK (desire_points_before > 0),
    desire_points_after  SMALLINT    NOT NULL CHECK (desire_points_after >= 0),
    sqlite_artifact_uri  TEXT        NOT NULL UNIQUE,
    artifact_dek_wrapped BYTEA,
    created_at           TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_ejaculation_records_father_sim
    ON character_registry.ejaculation_records (father_id, occurred_at_sim DESC);

CREATE INDEX IF NOT EXISTS idx_ejaculation_records_sim_run
    ON character_registry.ejaculation_records (simulation_run_id);

CREATE OR REPLACE FUNCTION character_registry.fn_ejaculation_records_father_check()
RETURNS TRIGGER
LANGUAGE plpgsql
SET search_path = character_registry, pg_catalog
AS $$
DECLARE
    v_run_male UUID;
BEGIN
    SELECT male_character_id INTO v_run_male FROM character_registry.simulation_runs WHERE id = NEW.simulation_run_id;
    IF v_run_male IS DISTINCT FROM NEW.father_id THEN
        RAISE EXCEPTION 'ejaculation_records.father_id must match simulation_runs.male_character_id'
            USING ERRCODE = 'check_violation';
    END IF;
    RETURN NEW;
END
$$;

DROP TRIGGER IF EXISTS trg_ejaculation_records_father_check ON character_registry.ejaculation_records;
CREATE TRIGGER trg_ejaculation_records_father_check
    BEFORE INSERT ON character_registry.ejaculation_records
    FOR EACH ROW
    EXECUTE FUNCTION character_registry.fn_ejaculation_records_father_check();

DROP TRIGGER IF EXISTS trg_ejaculation_records_forbid_delete ON character_registry.ejaculation_records;
CREATE TRIGGER trg_ejaculation_records_forbid_delete
    BEFORE DELETE ON character_registry.ejaculation_records
    FOR EACH ROW
    EXECUTE FUNCTION character_registry.fn_reject_immutable_mutation();

COMMENT ON COLUMN character_registry.ejaculation_records.artifact_dek_wrapped IS
    'TIER_2_COLUMN_ENCRYPTED: Per-event 256-bit SQLite DEK wrapped with SQLITE_GAMETES_KEK_FILE via hpke.MLKEM1024P384(); set NULL on TTL purge for crypto-shredding.';

-- 29. character_registry.pregnancies
CREATE TABLE IF NOT EXISTS character_registry.pregnancies (
    id                        UUID        PRIMARY KEY DEFAULT uuidv7(),
    child_character_id        UUID        NOT NULL UNIQUE REFERENCES character_registry.characters(id),
    mother_id                 UUID        NOT NULL REFERENCES character_registry.characters(id),
    group_id                  UUID,
    simulation_run_id         UUID        NOT NULL REFERENCES character_registry.simulation_runs(id),
    gestation_cohort_id       UUID,
    outcome                   TEXT        NOT NULL CHECK (outcome IN ('ONGOING', 'LIVE_BIRTH', 'PRENATAL_LOSS')),
    loss_stage                TEXT        CHECK (loss_stage IS NULL OR loss_stage IN ('PRE_IMPLANTATION_LOSS', 'EARLY_MISCARRIAGE', 'LATE_MISCARRIAGE', 'STILLBIRTH')),
    gestational_age_days      SMALLINT    NOT NULL DEFAULT 0 CHECK (gestational_age_days >= 0),
    is_clinically_recognized    BOOLEAN     NOT NULL DEFAULT false,
    risk_band                 TEXT        NOT NULL CHECK (risk_band IN ('LOW', 'MODERATE', 'ELEVATED', 'HIGH')),
    primary_cause_category    TEXT,
    contributing_factors_enc  BYTEA       NOT NULL,
    started_at_sim            TIMESTAMPTZ NOT NULL,
    resolved_at_sim           TIMESTAMPTZ,
    recovery_end_sim          TIMESTAMPTZ NOT NULL,
    is_reappearance_pregnancy BOOLEAN     NOT NULL DEFAULT false,
    service_version           TEXT        NOT NULL,
    created_at                TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK (recovery_end_sim > started_at_sim),
    CHECK (
        (outcome = 'PRENATAL_LOSS' AND loss_stage IS NOT NULL AND resolved_at_sim IS NOT NULL)
        OR (outcome = 'LIVE_BIRTH' AND loss_stage IS NULL AND resolved_at_sim IS NOT NULL)
        OR (outcome = 'ONGOING' AND loss_stage IS NULL AND resolved_at_sim IS NULL)
    ),
    CONSTRAINT excl_pregnancies_no_overlap_except_twins EXCLUDE USING gist (
        mother_id WITH =,
        (COALESCE(gestation_cohort_id, id)) WITH <>,
        tstzrange(started_at_sim, recovery_end_sim, '[)') WITH &&
    )
);

CREATE INDEX IF NOT EXISTS idx_pregnancies_mother_window
    ON character_registry.pregnancies (mother_id, started_at_sim, recovery_end_sim);

CREATE INDEX IF NOT EXISTS idx_pregnancies_group_outcome
    ON character_registry.pregnancies (group_id, outcome)
    WHERE group_id IS NOT NULL;

CREATE INDEX IF NOT EXISTS idx_pregnancies_gestation_cohort
    ON character_registry.pregnancies (gestation_cohort_id)
    WHERE gestation_cohort_id IS NOT NULL;

CREATE OR REPLACE FUNCTION character_registry.fn_pregnancies_before_insert()
RETURNS TRIGGER
LANGUAGE plpgsql
SET search_path = character_registry, pg_catalog
AS $$
DECLARE
    v_run_female UUID;
    v_run_group  UUID;
BEGIN
    SELECT female_character_id, group_id
      INTO v_run_female, v_run_group
      FROM character_registry.simulation_runs
     WHERE id = NEW.simulation_run_id;

    IF v_run_female IS DISTINCT FROM NEW.mother_id THEN
        RAISE EXCEPTION 'pregnancies.mother_id must match simulation_runs.female_character_id'
            USING ERRCODE = 'check_violation';
    END IF;
    IF NEW.group_id IS DISTINCT FROM v_run_group THEN
        RAISE EXCEPTION 'pregnancies.group_id must match simulation_runs.group_id'
            USING ERRCODE = 'check_violation';
    END IF;
    RETURN NEW;
END
$$;

DROP TRIGGER IF EXISTS trg_pregnancies_before_insert ON character_registry.pregnancies;
CREATE TRIGGER trg_pregnancies_before_insert
    BEFORE INSERT ON character_registry.pregnancies
    FOR EACH ROW
    EXECUTE FUNCTION character_registry.fn_pregnancies_before_insert();

DROP TRIGGER IF EXISTS trg_pregnancies_forbid_delete ON character_registry.pregnancies;
CREATE TRIGGER trg_pregnancies_forbid_delete
    BEFORE DELETE ON character_registry.pregnancies
    FOR EACH ROW
    EXECUTE FUNCTION character_registry.fn_reject_immutable_mutation();

COMMENT ON TABLE character_registry.pregnancies IS
    'Authoritative maternal pregnancies and recovery windows guarded by btree_gist twin-cohort exclusion (docs/domain/data-models.md §5.4).';

-- =============================================================================
-- LEVEL 4 — Append-Only Temporal Attribute History Ledger
-- =============================================================================

-- 30. character_registry.character_attribute_history
CREATE TABLE IF NOT EXISTS character_registry.character_attribute_history (
    id                             UUID        PRIMARY KEY DEFAULT uuidv7(),
    character_id                   UUID        NOT NULL REFERENCES character_registry.characters(id),
    source_group_id                UUID,
    pregnancy_id                   UUID        REFERENCES character_registry.pregnancies(id),
    effective_at_sim               TIMESTAMPTZ NOT NULL,
    attribute_domain               TEXT        NOT NULL CHECK (attribute_domain IN (
        'APPEARANCE', 'ANTHROPOMETRIC', 'HEALTH', 'INTERCOURSE', 'MEDICATION', 'REPRODUCTION', 'LIFECYCLE'
    )),
    attribute_key                  TEXT        NOT NULL CHECK (char_length(trim(attribute_key)) > 0),
    previous_value_enc             BYTEA,
    new_value_enc                  BYTEA       NOT NULL,
    change_source                  TEXT        NOT NULL CHECK (change_source IN (
        'SIM_TICK', 'SIM_GENERATION', 'RP_LIFESTYLE', 'RP_MEDICATION', 'RP_EVENT',
        'GM_ADJUSTMENT', 'GESTATION', 'PRENATAL_LOSS', 'REAPPEARANCE_GESTATION',
        'REAPPEARANCE_PRENATAL_LOSS', 'LIFECYCLE'
    )),
    is_reappearance_pregnancy_write BOOLEAN    NOT NULL DEFAULT false,
    service_version                TEXT        NOT NULL,
    recorded_at                    TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK (
        NOT is_reappearance_pregnancy_write
        OR (pregnancy_id IS NOT NULL AND change_source IN ('REAPPEARANCE_GESTATION', 'REAPPEARANCE_PRENATAL_LOSS'))
    )
);

CREATE INDEX IF NOT EXISTS idx_character_attribute_history_skip_scan
    ON character_registry.character_attribute_history (character_id, attribute_key, effective_at_sim DESC);

CREATE INDEX IF NOT EXISTS idx_character_attribute_history_reappearance
    ON character_registry.character_attribute_history (character_id, pregnancy_id, effective_at_sim DESC)
    WHERE pregnancy_id IS NOT NULL;

CREATE OR REPLACE FUNCTION character_registry.fn_attribute_history_before_insert()
RETURNS TRIGGER
LANGUAGE plpgsql
SET search_path = character_registry, pg_catalog
AS $$
DECLARE
    v_gender      TEXT;
    v_life_status TEXT;
    v_mother_id   UUID;
    v_preg_group  UUID;
    v_is_reapp    BOOLEAN;
    v_start       TIMESTAMPTZ;
    v_recovery    TIMESTAMPTZ;
BEGIN
    SELECT gender, life_simulation_status
      INTO v_gender, v_life_status
      FROM character_registry.characters
     WHERE id = NEW.character_id;

    IF v_life_status IS NULL THEN
        RAISE EXCEPTION 'character % not found', NEW.character_id
            USING ERRCODE = 'foreign_key_violation';
    END IF;

    IF NOT NEW.is_reappearance_pregnancy_write THEN
        IF v_life_status = 'COMPLETED' THEN
            RAISE EXCEPTION 'cannot append non-pregnancy attribute history to COMPLETED character % (REPLAY_IMMUTABLE)', NEW.character_id
                USING ERRCODE = 'check_violation';
        END IF;
        RETURN NEW;
    END IF;

    IF v_gender IS DISTINCT FROM 'FEMALE' THEN
        RAISE EXCEPTION 'reappearance pregnancy history writes require FEMALE character'
            USING ERRCODE = 'check_violation';
    END IF;

    SELECT mother_id, group_id, is_reappearance_pregnancy, started_at_sim, recovery_end_sim
      INTO v_mother_id, v_preg_group, v_is_reapp, v_start, v_recovery
      FROM character_registry.pregnancies
     WHERE id = NEW.pregnancy_id;

    IF v_mother_id IS NULL OR v_mother_id <> NEW.character_id OR NOT v_is_reapp THEN
        RAISE EXCEPTION 'reappearance pregnancy % does not match FEMALE mother %', NEW.pregnancy_id, NEW.character_id
            USING ERRCODE = 'check_violation';
    END IF;
    IF NEW.source_group_id IS DISTINCT FROM v_preg_group THEN
        RAISE EXCEPTION 'reappearance history write source_group_id must match pregnancy group_id'
            USING ERRCODE = 'check_violation';
    END IF;
    IF NEW.effective_at_sim < v_start OR NEW.effective_at_sim > v_recovery THEN
        RAISE EXCEPTION 'reappearance history effective_at_sim falls outside [started_at_sim, recovery_end_sim]'
            USING ERRCODE = 'check_violation';
    END IF;

    RETURN NEW;
END
$$;

DROP TRIGGER IF EXISTS trg_attribute_history_before_insert ON character_registry.character_attribute_history;
CREATE TRIGGER trg_attribute_history_before_insert
    BEFORE INSERT ON character_registry.character_attribute_history
    FOR EACH ROW
    EXECUTE FUNCTION character_registry.fn_attribute_history_before_insert();

DROP TRIGGER IF EXISTS trg_attribute_history_immutable ON character_registry.character_attribute_history;
CREATE TRIGGER trg_attribute_history_immutable
    BEFORE UPDATE OR DELETE ON character_registry.character_attribute_history
    FOR EACH ROW
    EXECUTE FUNCTION character_registry.fn_reject_immutable_mutation();

COMMENT ON TABLE character_registry.character_attribute_history IS
    'Append-only temporal attribute ledger enforcing REPLAY_IMMUTABLE and Concept §2.8.3 reappearance pregnancy isolation (REVOKE UPDATE, DELETE).';
COMMENT ON COLUMN character_registry.character_attribute_history.previous_value_enc IS
    'TIER_2_COLUMN_ENCRYPTED: ppenc1 AEAD ciphertext bound to (character_id, id, attribute_key, effective_at_sim) AAD.';
COMMENT ON COLUMN character_registry.character_attribute_history.new_value_enc IS
    'TIER_2_COLUMN_ENCRYPTED: ppenc1 AEAD ciphertext bound to (character_id, id, attribute_key, effective_at_sim) AAD.';

-- =============================================================================
-- LEAST-PRIVILEGE RUNTIME HARDENING GRANTS (character_registry_app)
-- =============================================================================

DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'character_registry_app') THEN
        REVOKE INSERT, UPDATE, DELETE ON TABLE
            character_registry.schema_migrations,
            character_registry.medical_drug_catalog
            FROM character_registry_app;

        REVOKE UPDATE, DELETE ON TABLE
            character_registry.character_parents,
            character_registry.character_genomes,
            character_registry.character_generation_records,
            character_registry.weight_adjustments,
            character_registry.health_adjustments,
            character_registry.lifecycle_events,
            character_registry.roleplay_events,
            character_registry.character_attribute_history
            FROM character_registry_app;

        REVOKE DELETE ON TABLE
            character_registry.encryption_keys,
            character_registry.characters,
            character_registry.character_egg_reserves,
            character_registry.menstruation_cycles,
            character_registry.character_transfers,
            character_registry.simulation_runs,
            character_registry.ejaculation_records,
            character_registry.pregnancies
            FROM character_registry_app;
    END IF;
END
$$;
