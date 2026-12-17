-- SPDX-License-Identifier: BSD-3-Clause
-- PrincessPink — Bounded Context 2 (`website.*`) Authoritative PostgreSQL 19+ Schema
--
-- Governing Specifications:
--   - docs/domain/data-models.md §5.2 (9 tables, >=3NF, strictly acyclic L0 -> L1 -> L2)
--   - ADR-0001 (PostgreSQL 19+, native uuidv7(), ON CONFLICT DO SELECT)
--   - ADR-0013 (Built-in pure-Go Static Website Service, 6-page public allow-list, /portal/* snapshots)
--   - ADR-0017 (Least-privilege website_migrator vs website_app separation)
--   - ADR-0024 (Four-layer quantum-safe encryption: Tier 0..3 column/field classification)

DO $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM pg_namespace WHERE nspname = 'website') THEN
        CREATE SCHEMA website;
    END IF;
END
$$;

-- =============================================================================
-- LEVEL 0 — Infrastructure & Root Tables (Zero Foreign Keys)
-- =============================================================================

-- 1. website.schema_migrations
CREATE TABLE IF NOT EXISTS website.schema_migrations (
    version    BIGINT      PRIMARY KEY,
    applied_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

COMMENT ON TABLE website.schema_migrations IS
    'Forward-only SQL migration ledger owned exclusively by website_migrator (ADR-0017).';
COMMENT ON COLUMN website.schema_migrations.version IS
    'TIER_0_PUBLIC_STRUCTURAL: Monotonic numeric migration version identifier.';
COMMENT ON COLUMN website.schema_migrations.applied_at IS
    'TIER_0_PUBLIC_STRUCTURAL: UTC timestamp when the migration was committed.';

-- 2. website.encryption_keys
CREATE TABLE IF NOT EXISTS website.encryption_keys (
    key_version SMALLINT    PRIMARY KEY CHECK (key_version >= 1),
    dek_id      UUID        NOT NULL UNIQUE DEFAULT uuidv7(),
    wrap_alg    TEXT        NOT NULL CHECK (wrap_alg IN ('HPKE_MLKEM1024_P384_AES256GCM', 'AZURE_HSM_CMK')),
    wrapped_dek BYTEA       NOT NULL,
    aead_alg    TEXT        NOT NULL CHECK (aead_alg IN ('AES_256_GCM', 'XCHACHA20_POLY1305')),
    status      TEXT        NOT NULL CHECK (status IN ('ACTIVE', 'DECRYPT_ONLY', 'RETIRED')),
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    rotated_at  TIMESTAMPTZ
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_website_encryption_keys_single_active
    ON website.encryption_keys (status)
    WHERE status = 'ACTIVE';

COMMENT ON TABLE website.encryption_keys IS
    'Per-schema quantum-safe DEK keyring wrapped by isolated WEBSITE_KEK_FILE (ADR-0024); REVOKE DELETE from website_app.';
COMMENT ON COLUMN website.encryption_keys.key_version IS
    'TIER_0_PUBLIC_STRUCTURAL: 1-based monotonic DEK version embedded in ppenc1 headers.';
COMMENT ON COLUMN website.encryption_keys.dek_id IS
    'TIER_0_PUBLIC_STRUCTURAL: RFC 9562 UUIDv7 identifier of the wrapped DEK entry.';
COMMENT ON COLUMN website.encryption_keys.wrap_alg IS
    'TIER_0_PUBLIC_STRUCTURAL: Post-quantum hybrid HPKE or Azure HSM CMK key-wrapping algorithm.';
COMMENT ON COLUMN website.encryption_keys.wrapped_dek IS
    'TIER_2_COLUMN_ENCRYPTED: KEK-wrapped 256-bit schema DEK ciphertext (PPKW/HPKE ML-KEM-1024+P-384).';
COMMENT ON COLUMN website.encryption_keys.aead_alg IS
    'TIER_0_PUBLIC_STRUCTURAL: Symmetric AEAD cipher paired with this DEK (AES_256_GCM or XCHACHA20_POLY1305).';
COMMENT ON COLUMN website.encryption_keys.status IS
    'TIER_0_PUBLIC_STRUCTURAL: Key rotation lifecycle state (ACTIVE, DECRYPT_ONLY, RETIRED).';
COMMENT ON COLUMN website.encryption_keys.created_at IS
    'TIER_0_PUBLIC_STRUCTURAL: UTC creation timestamp.';
COMMENT ON COLUMN website.encryption_keys.rotated_at IS
    'TIER_0_PUBLIC_STRUCTURAL: UTC timestamp when superseded from ACTIVE.';

-- 3. website.pages
CREATE TABLE IF NOT EXISTS website.pages (
    id             UUID        PRIMARY KEY DEFAULT uuidv7(),
    slug           TEXT        NOT NULL,
    page_type      TEXT        NOT NULL CHECK (page_type IN ('LANDING_PAGE', 'IMPRINT', 'PRIVACY_POLICY', 'CUSTOM_STATIC')),
    locale         TEXT        NOT NULL DEFAULT 'en',
    is_system_page BOOLEAN     GENERATED ALWAYS AS (page_type IN ('LANDING_PAGE', 'IMPRINT', 'PRIVACY_POLICY')) STORED,
    access_scope   TEXT        GENERATED ALWAYS AS (
        CASE
            WHEN page_type IN ('LANDING_PAGE', 'IMPRINT', 'PRIVACY_POLICY') THEN 'PUBLIC'
            ELSE 'AUTHENTICATED_RBAC'
        END
    ) STORED,
    version        BIGINT      NOT NULL DEFAULT 1 CHECK (version >= 1),
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (slug, locale),
    CONSTRAINT chk_website_pages_type_slug_lock CHECK (
        (page_type = 'LANDING_PAGE' AND slug = 'landing')
        OR (page_type = 'IMPRINT' AND slug = 'imprint')
        OR (page_type = 'PRIVACY_POLICY' AND slug = 'privacy')
        OR (page_type = 'CUSTOM_STATIC' AND slug NOT IN ('landing', 'imprint', 'privacy'))
    ),
    CONSTRAINT chk_website_pages_non_system_never_public CHECK (
        is_system_page OR access_scope = 'AUTHENTICATED_RBAC'
    ),
    CONSTRAINT chk_website_pages_slug_format CHECK (
        slug ~ '^[a-z0-9]+(?:-[a-z0-9]+)*$' AND char_length(slug) BETWEEN 1 AND 80
    ),
    CONSTRAINT chk_website_pages_locale_format CHECK (
        char_length(trim(locale)) BETWEEN 2 AND 16
    )
);

CREATE INDEX IF NOT EXISTS idx_website_pages_scope_slug_locale
    ON website.pages (access_scope, slug, locale);

CREATE OR REPLACE FUNCTION website.fn_pages_protect_system_and_identity()
RETURNS TRIGGER
LANGUAGE plpgsql
SET search_path = website, pg_catalog
AS $$
BEGIN
    IF TG_OP = 'DELETE' THEN
        IF OLD.is_system_page THEN
            RAISE EXCEPTION 'protected system page % (%) cannot be deleted (ADR-0013)', OLD.slug, OLD.page_type
                USING ERRCODE = 'check_violation';
        END IF;
        RETURN OLD;
    END IF;

    IF OLD.id IS DISTINCT FROM NEW.id
        OR OLD.page_type IS DISTINCT FROM NEW.page_type
        OR OLD.slug IS DISTINCT FROM NEW.slug
        OR OLD.locale IS DISTINCT FROM NEW.locale THEN
        RAISE EXCEPTION 'website.pages immutable identity columns (id, page_type, slug, locale) cannot be modified'
            USING ERRCODE = 'check_violation';
    END IF;
    RETURN NEW;
END
$$;

DROP TRIGGER IF EXISTS trg_website_pages_protect_system_delete ON website.pages;
CREATE TRIGGER trg_website_pages_protect_system_delete
    BEFORE DELETE ON website.pages
    FOR EACH ROW
    EXECUTE FUNCTION website.fn_pages_protect_system_and_identity();

DROP TRIGGER IF EXISTS trg_website_pages_protect_identity_update ON website.pages;
CREATE TRIGGER trg_website_pages_protect_identity_update
    BEFORE UPDATE ON website.pages
    FOR EACH ROW
    EXECUTE FUNCTION website.fn_pages_protect_system_and_identity();

COMMENT ON TABLE website.pages IS
    'Authoritative registry of PrincessPink static pages: strictly 3 PUBLIC system pages (landing, imprint, privacy) plus AUTHENTICATED_RBAC CUSTOM_STATIC pages (ADR-0013).';
COMMENT ON COLUMN website.pages.id IS
    'TIER_0_PUBLIC_STRUCTURAL: RFC 9562 UUIDv7 page identifier.';
COMMENT ON COLUMN website.pages.slug IS
    'TIER_0_PUBLIC_STRUCTURAL: Canonical URL slug (locked to landing/imprint/privacy for system pages).';
COMMENT ON COLUMN website.pages.page_type IS
    'TIER_0_PUBLIC_STRUCTURAL: Page classification (LANDING_PAGE, IMPRINT, PRIVACY_POLICY, CUSTOM_STATIC).';
COMMENT ON COLUMN website.pages.locale IS
    'TIER_0_PUBLIC_STRUCTURAL: BCP-47 locale tag (default en).';
COMMENT ON COLUMN website.pages.is_system_page IS
    'TIER_0_PUBLIC_STRUCTURAL: Generated boolean true exclusively for the 3 protected public system pages.';
COMMENT ON COLUMN website.pages.access_scope IS
    'TIER_0_PUBLIC_STRUCTURAL: Generated access classification (PUBLIC exclusively for system pages; AUTHENTICATED_RBAC for all CUSTOM_STATIC pages).';
COMMENT ON COLUMN website.pages.version IS
    'TIER_0_PUBLIC_STRUCTURAL: Monotonic optimistic concurrency version counter.';
COMMENT ON COLUMN website.pages.created_at IS
    'TIER_0_PUBLIC_STRUCTURAL: UTC page creation timestamp.';
COMMENT ON COLUMN website.pages.updated_at IS
    'TIER_0_PUBLIC_STRUCTURAL: UTC last metadata or publication timestamp.';

-- 4. website.service_result_snapshots
CREATE TABLE IF NOT EXISTS website.service_result_snapshots (
    id              UUID        PRIMARY KEY DEFAULT uuidv7(),
    widget_key      TEXT        NOT NULL UNIQUE CHECK (widget_key IN ('world_chat_directory', 'population_stats', 'community_almanacs', 'codex_stats', 'platform_status')),
    source_service  TEXT        NOT NULL CHECK (char_length(trim(source_service)) > 0),
    payload_enc     BYTEA       NOT NULL,
    content_sha384  TEXT        NOT NULL CHECK (content_sha384 ~ '^[0-9a-f]{96}$'),
    refreshed_at    TIMESTAMPTZ NOT NULL,
    expires_at      TIMESTAMPTZ NOT NULL,
    service_version TEXT        NOT NULL CHECK (char_length(trim(service_version)) > 0)
);

CREATE INDEX IF NOT EXISTS idx_website_service_result_snapshots_expires
    ON website.service_result_snapshots (expires_at);

COMMENT ON TABLE website.service_result_snapshots IS
    'Encrypted buffered /portal/* service-result summaries supporting authenticated role-gated portal rendering and Eco Modus graceful degradation (ADR-0013, ADR-0018, ADR-0024).';
COMMENT ON COLUMN website.service_result_snapshots.id IS
    'TIER_0_PUBLIC_STRUCTURAL: RFC 9562 UUIDv7 snapshot identifier.';
COMMENT ON COLUMN website.service_result_snapshots.widget_key IS
    'TIER_0_PUBLIC_STRUCTURAL: Closed portal widget slot identifier.';
COMMENT ON COLUMN website.service_result_snapshots.source_service IS
    'TIER_0_PUBLIC_STRUCTURAL: Producing upstream PrincessPink microservice name.';
COMMENT ON COLUMN website.service_result_snapshots.payload_enc IS
    'TIER_2_COLUMN_ENCRYPTED: ppenc1 AEAD ciphertext of sanitized non-PII JSON snapshot payload.';
COMMENT ON COLUMN website.service_result_snapshots.content_sha384 IS
    'TIER_0_PUBLIC_STRUCTURAL: 96-char hex SHA-384 integrity digest of plaintext JSON payload.';
COMMENT ON COLUMN website.service_result_snapshots.refreshed_at IS
    'TIER_0_PUBLIC_STRUCTURAL: UTC timestamp when the snapshot was last refreshed.';
COMMENT ON COLUMN website.service_result_snapshots.expires_at IS
    'TIER_0_PUBLIC_STRUCTURAL: UTC freshness deadline after which snapshot is marked stale.';
COMMENT ON COLUMN website.service_result_snapshots.service_version IS
    'TIER_0_PUBLIC_STRUCTURAL: Producing source_service semantic version.';

-- 5. website.outbox_events
CREATE TABLE IF NOT EXISTS website.outbox_events (
    id           UUID        PRIMARY KEY DEFAULT uuidv7(),
    subject      TEXT        NOT NULL CHECK (char_length(trim(subject)) > 0),
    payload_enc  BYTEA       NOT NULL,
    headers      JSONB       NOT NULL DEFAULT '{}'::jsonb,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    published_at TIMESTAMPTZ
);

CREATE INDEX IF NOT EXISTS idx_website_outbox_events_unpublished
    ON website.outbox_events (created_at)
    WHERE published_at IS NULL;

COMMENT ON TABLE website.outbox_events IS
    'Transactional encrypted NATS JetStream outbox relayed onto stream WEBSITE_EVENTS (ADR-0013, ADR-0024).';
COMMENT ON COLUMN website.outbox_events.id IS
    'TIER_0_PUBLIC_STRUCTURAL: RFC 9562 UUIDv7 event identifier and Nats-Msg-Id deduplication key.';
COMMENT ON COLUMN website.outbox_events.subject IS
    'TIER_0_PUBLIC_STRUCTURAL: Target NATS JetStream subject (for example, website.page.published).';
COMMENT ON COLUMN website.outbox_events.payload_enc IS
    'TIER_2_COLUMN_ENCRYPTED: ppenc1 AEAD ciphertext of serialized commonv1.EventEnvelope bytes.';
COMMENT ON COLUMN website.outbox_events.headers IS
    'TIER_0_PUBLIC_STRUCTURAL: Non-PII trace context and correlation metadata headers.';
COMMENT ON COLUMN website.outbox_events.created_at IS
    'TIER_0_PUBLIC_STRUCTURAL: UTC outbox enqueue timestamp.';
COMMENT ON COLUMN website.outbox_events.published_at IS
    'TIER_0_PUBLIC_STRUCTURAL: UTC timestamp when relayed to NATS JetStream (NULL while pending).';

-- =============================================================================
-- LEVEL 1 — Tables Referencing Level 0 Tables
-- =============================================================================

-- 6. website.page_allowed_roles
CREATE TABLE IF NOT EXISTS website.page_allowed_roles (
    page_id   UUID NOT NULL REFERENCES website.pages (id) ON DELETE CASCADE,
    role_code TEXT NOT NULL CHECK (role_code IN ('PLAYER', 'GAME_MASTER', 'SYSTEM_ADMIN', 'SCIENTIST')),
    PRIMARY KEY (page_id, role_code)
);

CREATE OR REPLACE FUNCTION website.fn_page_allowed_roles_no_public()
RETURNS TRIGGER
LANGUAGE plpgsql
SET search_path = website, pg_catalog
AS $$
DECLARE
    v_is_system BOOLEAN;
BEGIN
    SELECT p.is_system_page INTO v_is_system
    FROM website.pages AS p
    WHERE p.id = NEW.page_id;

    IF v_is_system THEN
        RAISE EXCEPTION 'PUBLIC system page % cannot carry page_allowed_roles rows (ADR-0013)', NEW.page_id
            USING ERRCODE = 'check_violation';
    END IF;
    RETURN NEW;
END
$$;

DROP TRIGGER IF EXISTS trg_website_page_allowed_roles_no_public ON website.page_allowed_roles;
CREATE TRIGGER trg_website_page_allowed_roles_no_public
    BEFORE INSERT OR UPDATE ON website.page_allowed_roles
    FOR EACH ROW
    EXECUTE FUNCTION website.fn_page_allowed_roles_no_public();

CREATE OR REPLACE FUNCTION website.fn_page_allowed_roles_require_published_custom()
RETURNS TRIGGER
LANGUAGE plpgsql
SET search_path = website, pg_catalog
AS $$
DECLARE
    v_page_type    TEXT;
    v_is_published BOOLEAN;
    v_role_count   INT;
BEGIN
    SELECT p.page_type INTO v_page_type
    FROM website.pages AS p
    WHERE p.id = OLD.page_id;

    IF v_page_type = 'CUSTOM_STATIC' THEN
        SELECT EXISTS (
            SELECT 1 FROM website.page_publications AS pub WHERE pub.page_id = OLD.page_id
        ) INTO v_is_published;

        IF v_is_published THEN
            SELECT count(*) INTO v_role_count
            FROM website.page_allowed_roles AS par
            WHERE par.page_id = OLD.page_id;

            IF v_role_count < 1 THEN
                RAISE EXCEPTION 'published CUSTOM_STATIC page % must retain at least one allowed role (ADR-0013)', OLD.page_id
                    USING ERRCODE = 'check_violation';
            END IF;
        END IF;
    END IF;
    RETURN NULL;
END
$$;

DROP TRIGGER IF EXISTS trg_website_page_allowed_roles_require_published_custom ON website.page_allowed_roles;
CREATE CONSTRAINT TRIGGER trg_website_page_allowed_roles_require_published_custom
    AFTER DELETE OR UPDATE ON website.page_allowed_roles
    DEFERRABLE INITIALLY DEFERRED
    FOR EACH ROW
    EXECUTE FUNCTION website.fn_page_allowed_roles_require_published_custom();

COMMENT ON TABLE website.page_allowed_roles IS
    'Explicit RBAC role allow-list for CUSTOM_STATIC authenticated pages (strictly empty on PUBLIC system pages; ADR-0013).';
COMMENT ON COLUMN website.page_allowed_roles.page_id IS
    'TIER_0_PUBLIC_STRUCTURAL: Foreign key referencing website.pages(id).';
COMMENT ON COLUMN website.page_allowed_roles.role_code IS
    'TIER_0_PUBLIC_STRUCTURAL: Authorized platform RBAC role (PLAYER, GAME_MASTER, SYSTEM_ADMIN, SCIENTIST).';

-- 7. website.page_revisions
CREATE TABLE IF NOT EXISTS website.page_revisions (
    id                       UUID        PRIMARY KEY DEFAULT uuidv7(),
    page_id                  UUID        NOT NULL REFERENCES website.pages (id) ON DELETE RESTRICT,
    revision_number          INT         NOT NULL CHECK (revision_number >= 1),
    title                    TEXT        NOT NULL CHECK (char_length(trim(title)) BETWEEN 1 AND 200),
    meta_description         TEXT        NOT NULL DEFAULT '',
    content_markdown_enc     BYTEA       NOT NULL,
    rendered_html_enc        BYTEA       NOT NULL,
    content_sha384           TEXT        NOT NULL CHECK (content_sha384 ~ '^[0-9a-f]{96}$'),
    showcase_config          JSONB       NOT NULL DEFAULT '{}'::jsonb,
    status                   TEXT        NOT NULL CHECK (status IN ('DRAFT', 'PUBLISHED')),
    requires_operator_review BOOLEAN     NOT NULL DEFAULT false,
    change_summary_enc       BYTEA       NOT NULL,
    author_user_id           UUID        NOT NULL,
    service_version          TEXT        NOT NULL CHECK (char_length(trim(service_version)) > 0),
    created_at               TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (page_id, revision_number),
    UNIQUE (page_id, id)
);

CREATE OR REPLACE FUNCTION website.fn_page_revisions_enforce_guards()
RETURNS TRIGGER
LANGUAGE plpgsql
SET search_path = website, pg_catalog
AS $$
DECLARE
    v_access_scope TEXT;
BEGIN
    IF TG_OP = 'DELETE' THEN
        RAISE EXCEPTION 'website.page_revisions row % cannot be deleted (audit-sealed revision ledger; ADR-0013)', OLD.id
            USING ERRCODE = 'check_violation';
    END IF;

    IF TG_OP = 'UPDATE' THEN
        IF OLD.status = 'PUBLISHED' THEN
            RAISE EXCEPTION 'PUBLISHED revision % is permanently immutable (ADR-0013, data-models.md §5.2)', OLD.id
                USING ERRCODE = 'check_violation';
        END IF;
        IF OLD.id IS DISTINCT FROM NEW.id
            OR OLD.page_id IS DISTINCT FROM NEW.page_id
            OR OLD.revision_number IS DISTINCT FROM NEW.revision_number
            OR OLD.created_at IS DISTINCT FROM NEW.created_at THEN
            RAISE EXCEPTION 'website.page_revisions identity columns (id, page_id, revision_number, created_at) are immutable'
                USING ERRCODE = 'check_violation';
        END IF;
    END IF;

    SELECT p.access_scope INTO v_access_scope
    FROM website.pages AS p
    WHERE p.id = NEW.page_id;

    IF v_access_scope = 'PUBLIC' AND NEW.showcase_config <> '{}'::jsonb THEN
        RAISE EXCEPTION 'PUBLIC page % cannot carry non-empty showcase_config (ADR-0013)', NEW.page_id
            USING ERRCODE = 'check_violation';
    END IF;

    RETURN NEW;
END
$$;

DROP TRIGGER IF EXISTS trg_website_page_revisions_insert_update_guard ON website.page_revisions;
CREATE TRIGGER trg_website_page_revisions_insert_update_guard
    BEFORE INSERT OR UPDATE ON website.page_revisions
    FOR EACH ROW
    EXECUTE FUNCTION website.fn_page_revisions_enforce_guards();

DROP TRIGGER IF EXISTS trg_website_page_revisions_delete_guard ON website.page_revisions;
CREATE TRIGGER trg_website_page_revisions_delete_guard
    BEFORE DELETE ON website.page_revisions
    FOR EACH ROW
    EXECUTE FUNCTION website.fn_page_revisions_enforce_guards();

COMMENT ON TABLE website.page_revisions IS
    'Versioned static page revisions storing encrypted Markdown, sanitized HTML, SHA-384 integrity digests, and sealed PUBLISHED immutability (ADR-0013, ADR-0024).';
COMMENT ON COLUMN website.page_revisions.id IS
    'TIER_0_PUBLIC_STRUCTURAL: RFC 9562 UUIDv7 revision identifier.';
COMMENT ON COLUMN website.page_revisions.page_id IS
    'TIER_0_PUBLIC_STRUCTURAL: Owning website.pages(id) UUIDv7.';
COMMENT ON COLUMN website.page_revisions.revision_number IS
    'TIER_0_PUBLIC_STRUCTURAL: 1-based monotonic revision index scoped per page_id.';
COMMENT ON COLUMN website.page_revisions.title IS
    'TIER_0_PUBLIC_STRUCTURAL: Editorial page title.';
COMMENT ON COLUMN website.page_revisions.meta_description IS
    'TIER_0_PUBLIC_STRUCTURAL: Plain-text summary description.';
COMMENT ON COLUMN website.page_revisions.content_markdown_enc IS
    'TIER_2_COLUMN_ENCRYPTED: ppenc1 AEAD ciphertext of SYSTEM_ADMIN-authored Markdown source.';
COMMENT ON COLUMN website.page_revisions.rendered_html_enc IS
    'TIER_2_COLUMN_ENCRYPTED: ppenc1 AEAD ciphertext of allow-list sanitized HTML output.';
COMMENT ON COLUMN website.page_revisions.content_sha384 IS
    'TIER_0_PUBLIC_STRUCTURAL: 96-char hex SHA-384 digest (pinned by user-admin for /privacy Art. 7 consents).';
COMMENT ON COLUMN website.page_revisions.showcase_config IS
    'TIER_3_FIELD_ENCRYPTED_JSONB: Optional portal composition for CUSTOM_STATIC pages (enforced empty {} on PUBLIC pages).';
COMMENT ON COLUMN website.page_revisions.status IS
    'TIER_0_PUBLIC_STRUCTURAL: Revision lifecycle status (DRAFT or permanently sealed PUBLISHED).';
COMMENT ON COLUMN website.page_revisions.requires_operator_review IS
    'TIER_0_PUBLIC_STRUCTURAL: True on bootstrap seed placeholder system pages awaiting SYSTEM_ADMIN review.';
COMMENT ON COLUMN website.page_revisions.change_summary_enc IS
    'TIER_2_COLUMN_ENCRYPTED: ppenc1 AEAD ciphertext of editorial change summary.';
COMMENT ON COLUMN website.page_revisions.author_user_id IS
    'TIER_0_PUBLIC_STRUCTURAL: SYSTEM_ADMIN (or BootstrapSystemAuthorID) user UUIDv7.';
COMMENT ON COLUMN website.page_revisions.service_version IS
    'TIER_0_PUBLIC_STRUCTURAL: website-service SemVer that compiled this revision.';
COMMENT ON COLUMN website.page_revisions.created_at IS
    'TIER_0_PUBLIC_STRUCTURAL: UTC revision creation timestamp.';

-- 8. website.snapshot_required_roles
CREATE TABLE IF NOT EXISTS website.snapshot_required_roles (
    snapshot_id UUID NOT NULL REFERENCES website.service_result_snapshots (id) ON DELETE CASCADE,
    role_code   TEXT NOT NULL CHECK (role_code IN ('PLAYER', 'GAME_MASTER', 'SYSTEM_ADMIN', 'SCIENTIST')),
    PRIMARY KEY (snapshot_id, role_code)
);

COMMENT ON TABLE website.snapshot_required_roles IS
    'RBAC role allow-list per buffered /portal/* widget snapshot (ADR-0013, ADR-0015).';
COMMENT ON COLUMN website.snapshot_required_roles.snapshot_id IS
    'TIER_0_PUBLIC_STRUCTURAL: Foreign key referencing website.service_result_snapshots(id).';
COMMENT ON COLUMN website.snapshot_required_roles.role_code IS
    'TIER_0_PUBLIC_STRUCTURAL: Role permitted to inspect the buffered widget snapshot.';

-- =============================================================================
-- LEVEL 2 — Tables Referencing Level 1 & Level 0 Tables
-- =============================================================================

-- 9. website.page_publications
CREATE TABLE IF NOT EXISTS website.page_publications (
    page_id               UUID        PRIMARY KEY REFERENCES website.pages (id) ON DELETE RESTRICT,
    published_revision_id UUID        NOT NULL,
    published_by_user_id  UUID        NOT NULL,
    published_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at            TIMESTAMPTZ NOT NULL DEFAULT now(),
    FOREIGN KEY (page_id, published_revision_id) REFERENCES website.page_revisions (page_id, id) ON DELETE RESTRICT
);

CREATE OR REPLACE FUNCTION website.fn_page_publications_enforce_guards()
RETURNS TRIGGER
LANGUAGE plpgsql
SET search_path = website, pg_catalog
AS $$
DECLARE
    v_is_system  BOOLEAN;
    v_page_type  TEXT;
    v_rev_status TEXT;
    v_role_count INT;
BEGIN
    IF TG_OP = 'DELETE' THEN
        SELECT p.is_system_page INTO v_is_system
        FROM website.pages AS p
        WHERE p.id = OLD.page_id;

        IF v_is_system THEN
            RAISE EXCEPTION 'protected system page % cannot be unpublished (ADR-0013)', OLD.page_id
                USING ERRCODE = 'check_violation';
        END IF;
        RETURN OLD;
    END IF;

    SELECT r.status INTO v_rev_status
    FROM website.page_revisions AS r
    WHERE r.page_id = NEW.page_id AND r.id = NEW.published_revision_id;

    IF v_rev_status IS DISTINCT FROM 'PUBLISHED' THEN
        RAISE EXCEPTION 'page_publications target revision % must have status PUBLISHED (got %)', NEW.published_revision_id, v_rev_status
            USING ERRCODE = 'check_violation';
    END IF;

    SELECT p.page_type INTO v_page_type
    FROM website.pages AS p
    WHERE p.id = NEW.page_id;

    IF v_page_type = 'CUSTOM_STATIC' THEN
        SELECT count(*) INTO v_role_count
        FROM website.page_allowed_roles AS par
        WHERE par.page_id = NEW.page_id;

        IF v_role_count < 1 THEN
            RAISE EXCEPTION 'CUSTOM_STATIC page % requires at least one page_allowed_roles row prior to publication (ADR-0013)', NEW.page_id
                USING ERRCODE = 'check_violation';
        END IF;
    END IF;

    RETURN NEW;
END
$$;

DROP TRIGGER IF EXISTS trg_website_page_publications_insert_update_guard ON website.page_publications;
CREATE TRIGGER trg_website_page_publications_insert_update_guard
    BEFORE INSERT OR UPDATE ON website.page_publications
    FOR EACH ROW
    EXECUTE FUNCTION website.fn_page_publications_enforce_guards();

DROP TRIGGER IF EXISTS trg_website_page_publications_protect_system_unpublish ON website.page_publications;
CREATE TRIGGER trg_website_page_publications_protect_system_unpublish
    BEFORE DELETE ON website.page_publications
    FOR EACH ROW
    EXECUTE FUNCTION website.fn_page_publications_enforce_guards();

COMMENT ON TABLE website.page_publications IS
    'Live published revision pointer per static page supporting atomic publication and zero-mutation rollback (ADR-0013).';
COMMENT ON COLUMN website.page_publications.page_id IS
    'TIER_0_PUBLIC_STRUCTURAL: Primary and foreign key referencing website.pages(id).';
COMMENT ON COLUMN website.page_publications.published_revision_id IS
    'TIER_0_PUBLIC_STRUCTURAL: Currently active PUBLISHED revision UUIDv7.';
COMMENT ON COLUMN website.page_publications.published_by_user_id IS
    'TIER_0_PUBLIC_STRUCTURAL: SYSTEM_ADMIN (or BootstrapSystemAuthorID) user UUIDv7.';
COMMENT ON COLUMN website.page_publications.published_at IS
    'TIER_0_PUBLIC_STRUCTURAL: UTC timestamp when the current revision went live.';
COMMENT ON COLUMN website.page_publications.updated_at IS
    'TIER_0_PUBLIC_STRUCTURAL: UTC timestamp of the last publish or rollback pointer update.';

-- =============================================================================
-- HARDENING GRANTS — Least-Privilege Runtime Protection (ADR-0017, ADR-0024)
-- =============================================================================

DO $$
DECLARE
    v_app_role TEXT;
BEGIN
    REVOKE ALL ON ALL TABLES IN SCHEMA website FROM PUBLIC;

    FOREACH v_app_role IN ARRAY ARRAY['website_app', 'website_service_app']
    LOOP
        IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = v_app_role) THEN
            EXECUTE format('GRANT USAGE ON SCHEMA website TO %I', v_app_role);
            EXECUTE format('GRANT SELECT, INSERT, UPDATE, DELETE ON ALL TABLES IN SCHEMA website TO %I', v_app_role);
            EXECUTE format('REVOKE INSERT, UPDATE, DELETE ON website.schema_migrations FROM %I', v_app_role);
            EXECUTE format('REVOKE DELETE ON website.encryption_keys, website.page_revisions FROM %I', v_app_role);
        END IF;
    END LOOP;
END
$$;
