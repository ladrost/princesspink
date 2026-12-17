// SPDX-License-Identifier: BSD-3-Clause

package repository

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ladrost/princesspink/libs/crypto"
	"github.com/ladrost/princesspink/libs/uuid"
	"github.com/ladrost/princesspink/services/website-service/internal/domain"
)

const (
	pageRevisionsTableName   = "page_revisions"
	pageMarkdownColumn       = "content_markdown_enc"
	pageRenderedHTMLColumn   = "rendered_html_enc"
	pageChangeSummaryColumn  = "change_summary_enc"
	pageShowcaseConfigColumn = "showcase_config"
)

// sensitiveShowcasePointers lists JSON Pointers inside
// website.page_revisions.showcase_config encrypted via Tier 3 _ppenc JSONB
// field encryption (ADR-0024).
var sensitiveShowcasePointers = []string{
	"/editorial_notes",
	"/maintainer_note",
	"/private_notes",
}

// CreateCustomPageParams carries validated inputs for inserting a new
// CUSTOM_STATIC page, its RBAC role allow-list, and initial DRAFT revision 1.
type CreateCustomPageParams struct {
	// ShowcaseConfig optionally defines authenticated portal widgets for revision 1.
	ShowcaseConfig map[string]any

	// Slug is the validated lowercase custom slug.
	Slug string

	// Locale is the normalized BCP-47 locale tag.
	Locale string

	// Title is the validated page title.
	Title string

	// MetaDescription is the validated plain-text page summary.
	MetaDescription string

	// ContentMarkdown is the normalized Markdown source.
	ContentMarkdown string

	// RenderedHTML is the allow-list sanitized HTML output.
	RenderedHTML string

	// ContentSHA384 is the 96-character lowercase hex digest.
	ContentSHA384 string

	// ChangeSummary describes the initial editorial draft.
	ChangeSummary string

	// ServiceVersion stamps the producing website-service SemVer.
	ServiceVersion string

	// AllowedRoles lists deduplicated roles permitted to view the custom page.
	AllowedRoles []domain.Role

	// AuthorUserID identifies the authoring SYSTEM_ADMIN.
	AuthorUserID uuid.UserID
}

// SavePageDraftParams carries validated inputs for creating or updating a DRAFT
// revision under optimistic concurrency control.
type SavePageDraftParams struct {
	// DraftRevisionID optionally targets an existing DRAFT revision to overwrite.
	DraftRevisionID *uuid.UUID

	// ShowcaseConfig holds portal showcase config (must be nil/empty on PUBLIC pages).
	ShowcaseConfig map[string]any

	// Title is the validated editorial title.
	Title string

	// MetaDescription is the validated plain-text summary.
	MetaDescription string

	// ContentMarkdown is the normalized Markdown source.
	ContentMarkdown string

	// RenderedHTML is the allow-list sanitized HTML output.
	RenderedHTML string

	// ContentSHA384 is the 96-character lowercase hex digest.
	ContentSHA384 string

	// ChangeSummary describes the editorial edit.
	ChangeSummary string

	// ServiceVersion stamps the producing website-service SemVer.
	ServiceVersion string

	// AllowedRoles optionally updates page_allowed_roles on CUSTOM_STATIC pages.
	AllowedRoles []domain.Role

	// PageID identifies the target website.pages row.
	PageID uuid.UUID

	// ExpectedVersion enforces optimistic locking against website.pages.version.
	ExpectedVersion int64

	// AuthorUserID identifies the authoring SYSTEM_ADMIN.
	AuthorUserID uuid.UserID
}

type outboxEventBuilder func(page domain.StaticPage, rev domain.PageRevision, previousRevID *uuid.UUID, publishedAt time.Time) (domain.OutboxEvent, error)

// PublishPageRevisionParams carries inputs for sealing a DRAFT revision as
// PUBLISHED and switching website.page_publications.
type PublishPageRevisionParams struct {
	// BuildOutbox optionally constructs an outbox event inserted atomically.
	BuildOutbox outboxEventBuilder

	// PageID identifies the target page.
	PageID uuid.UUID

	// RevisionID identifies the DRAFT revision to seal and publish.
	RevisionID uuid.UUID

	// PublishedByUserID identifies the publishing SYSTEM_ADMIN.
	PublishedByUserID uuid.UserID

	// ExpectedVersion enforces optimistic locking against website.pages.version.
	ExpectedVersion int64
}

// RollbackPageParams carries inputs for pointing website.page_publications back
// to an earlier immutable PUBLISHED revision.
type RollbackPageParams struct {
	// BuildOutbox optionally constructs an outbox event inserted atomically.
	BuildOutbox outboxEventBuilder

	// PageID identifies the target page.
	PageID uuid.UUID

	// TargetRevisionID identifies the earlier PUBLISHED revision.
	TargetRevisionID uuid.UUID

	// PublishedByUserID identifies the SYSTEM_ADMIN executing the rollback.
	PublishedByUserID uuid.UserID

	// ExpectedVersion enforces optimistic locking against website.pages.version.
	ExpectedVersion int64
}

// BootstrapPageSeed defines one idempotent first-run page seed executed by
// `website-service bootstrap`.
type BootstrapPageSeed struct {
	// ShowcaseConfig holds optional portal widget configuration (empty on PUBLIC pages).
	ShowcaseConfig map[string]any

	// Slug is the canonical page slug.
	Slug string

	// PageType classifies system pages vs. CUSTOM_STATIC pages.
	PageType domain.PageType

	// Locale is the BCP-47 locale tag (default "en").
	Locale string

	// Title is the seeded page title.
	Title string

	// MetaDescription is the seeded page meta description.
	MetaDescription string

	// ContentMarkdown is the seeded Markdown content.
	ContentMarkdown string

	// RenderedHTML is the sanitized HTML compiled from ContentMarkdown.
	RenderedHTML string

	// ContentSHA384 is the deterministic 96-character SHA-384 integrity digest.
	ContentSHA384 string

	// ChangeSummary records the bootstrap seed description.
	ChangeSummary string

	// ServiceVersion stamps the seeding website-service SemVer.
	ServiceVersion string

	// AllowedRoles lists allowed roles for CUSTOM_STATIC seeded pages.
	AllowedRoles []domain.Role

	// RequiresOperatorReview flags bootstrap placeholders awaiting operator review.
	RequiresOperatorReview bool
}

// PageRepository provides encrypted PostgreSQL 19+ persistence for
// website.pages, website.page_allowed_roles, website.page_revisions, and
// website.page_publications.
type PageRepository struct {
	pool    txBeginner
	keyRing *crypto.KeyRing
	outbox  *OutboxStore
}

// NewPageRepository constructs a [PageRepository].
func NewPageRepository(pool *pgxpool.Pool, keyRing *crypto.KeyRing, outbox *OutboxStore) (*PageRepository, error) {
	if pool == nil {
		return nil, fmt.Errorf("%w: postgres pool must not be nil", domain.ErrInvalidArgument)
	}
	return newPageRepository(pool, keyRing, outbox)
}

func newPageRepository(db txBeginner, keyRing *crypto.KeyRing, outbox *OutboxStore) (*PageRepository, error) {
	if db == nil {
		return nil, fmt.Errorf("%w: postgres pool must not be nil", domain.ErrInvalidArgument)
	}
	if keyRing == nil {
		return nil, fmt.Errorf("%w: key ring must not be nil", domain.ErrInvalidArgument)
	}
	return &PageRepository{
		pool:    db,
		keyRing: keyRing,
		outbox:  outbox,
	}, nil
}

// GetPublishedPublicSystemPage loads the active published [domain.PageView] for
// one of the three strictly public system pages (LANDING_PAGE, IMPRINT,
// PRIVACY_POLICY).
func (r *PageRepository) GetPublishedPublicSystemPage(
	ctx context.Context,
	pageType domain.PublicSystemPageType,
	locale string,
) (domain.PageView, error) {
	if r == nil || r.pool == nil || r.keyRing == nil {
		return domain.PageView{}, fmt.Errorf("%w: page repository is not initialized", domain.ErrFailedPrecondition)
	}
	if !pageType.IsValid() {
		return domain.PageView{}, fmt.Errorf("%w: invalid public system page type", domain.ErrInvalidArgument)
	}
	normLocale, err := domain.NormalizeLocale(locale)
	if err != nil {
		return domain.PageView{}, err
	}

	const querySQL = `
		SELECT
			p.id, p.slug, p.page_type, p.locale, p.is_system_page, p.access_scope, p.version, p.created_at, p.updated_at,
			r.id, r.page_id, r.revision_number, r.title, r.meta_description,
			r.content_markdown_enc, r.rendered_html_enc, r.content_sha384, r.showcase_config,
			r.status, r.requires_operator_review, r.change_summary_enc, r.author_user_id, r.service_version, r.created_at,
			pub.published_at, pub.published_by_user_id
		FROM website.pages AS p
		INNER JOIN website.page_publications AS pub ON pub.page_id = p.id
		INNER JOIN website.page_revisions AS r ON r.page_id = p.id AND r.id = pub.published_revision_id
		WHERE p.access_scope = 'PUBLIC'
		  AND p.is_system_page = true
		  AND p.page_type = $1
		  AND p.locale = $2
	`
	return r.scanPublishedPageView(ctx, r.pool, querySQL, pageType.ToPageType().String(), normLocale)
}

// GetPublishedCustomPage loads the active published [domain.PageView] and
// RBAC allow-list for an authenticated CUSTOM_STATIC page.
func (r *PageRepository) GetPublishedCustomPage(ctx context.Context, slug, locale string) (domain.PageView, error) {
	if r == nil || r.pool == nil || r.keyRing == nil {
		return domain.PageView{}, fmt.Errorf("%w: page repository is not initialized", domain.ErrFailedPrecondition)
	}
	normSlug, err := domain.ValidateSlug(domain.PageTypeCustomStatic, slug)
	if err != nil {
		return domain.PageView{}, err
	}
	normLocale, err := domain.NormalizeLocale(locale)
	if err != nil {
		return domain.PageView{}, err
	}

	const querySQL = `
		SELECT
			p.id, p.slug, p.page_type, p.locale, p.is_system_page, p.access_scope, p.version, p.created_at, p.updated_at,
			r.id, r.page_id, r.revision_number, r.title, r.meta_description,
			r.content_markdown_enc, r.rendered_html_enc, r.content_sha384, r.showcase_config,
			r.status, r.requires_operator_review, r.change_summary_enc, r.author_user_id, r.service_version, r.created_at,
			pub.published_at, pub.published_by_user_id
		FROM website.pages AS p
		INNER JOIN website.page_publications AS pub ON pub.page_id = p.id
		INNER JOIN website.page_revisions AS r ON r.page_id = p.id AND r.id = pub.published_revision_id
		WHERE p.access_scope = 'AUTHENTICATED_RBAC'
		  AND p.page_type = 'CUSTOM_STATIC'
		  AND p.slug = $1
		  AND p.locale = $2
	`
	view, err := r.scanPublishedPageView(ctx, r.pool, querySQL, normSlug, normLocale)
	if err != nil {
		return domain.PageView{}, err
	}
	roles, err := r.loadAllowedRoles(ctx, r.pool, view.Page.ID)
	if err != nil {
		return domain.PageView{}, err
	}
	view.Page.AllowedRoles = roles
	return view, nil
}

// ListPages lists all pages optionally filtered by accessScope and locale.
func (r *PageRepository) ListPages(
	ctx context.Context,
	accessScope *domain.PageAccessScope,
	localeFilter string,
) ([]domain.StaticPage, error) {
	if r == nil || r.pool == nil {
		return nil, fmt.Errorf("%w: page repository is not initialized", domain.ErrFailedPrecondition)
	}
	var (
		args  []any
		where []string
	)
	if accessScope != nil {
		if !accessScope.IsValid() {
			return nil, fmt.Errorf("%w: invalid access_scope filter", domain.ErrInvalidArgument)
		}
		args = append(args, accessScope.String())
		where = append(where, fmt.Sprintf("p.access_scope = $%d", len(args)))
	}
	if strings.TrimSpace(localeFilter) != "" {
		normLocale, err := domain.NormalizeLocale(localeFilter)
		if err != nil {
			return nil, err
		}
		args = append(args, normLocale)
		where = append(where, fmt.Sprintf("p.locale = $%d", len(args)))
	}

	var b strings.Builder
	b.WriteString(`
		SELECT
			p.id, p.slug, p.page_type, p.locale, p.is_system_page, p.access_scope,
			p.version, pub.published_revision_id, p.created_at, p.updated_at
		FROM website.pages AS p
		LEFT JOIN website.page_publications AS pub ON pub.page_id = p.id
	`)
	if len(where) > 0 {
		b.WriteString(" WHERE ")
		b.WriteString(strings.Join(where, " AND "))
	}
	b.WriteString(" ORDER BY p.is_system_page DESC, p.slug ASC, p.locale ASC")

	rows, err := r.pool.Query(ctx, b.String(), args...)
	if err != nil {
		return nil, fmt.Errorf("list website.pages: %w", mapPGError(err))
	}
	defer rows.Close()

	var pages []domain.StaticPage
	for rows.Next() {
		p, scanErr := scanStaticPageRow(rows)
		if scanErr != nil {
			return nil, fmt.Errorf("scan website.pages row: %w", scanErr)
		}
		pages = append(pages, p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate website.pages: %w", err)
	}

	for i := range pages {
		if !pages[i].IsSystemPage {
			roles, roleErr := r.loadAllowedRoles(ctx, r.pool, pages[i].ID)
			if roleErr != nil {
				return nil, roleErr
			}
			pages[i].AllowedRoles = roles
		}
	}
	return pages, nil
}

// ListPageRevisions returns all decrypted revisions for pageID ordered newest first.
func (r *PageRepository) ListPageRevisions(ctx context.Context, pageID uuid.UUID) ([]domain.PageRevision, error) {
	if r == nil || r.pool == nil || r.keyRing == nil {
		return nil, fmt.Errorf("%w: page repository is not initialized", domain.ErrFailedPrecondition)
	}
	if _, err := r.loadPageByID(ctx, r.pool, pageID, false); err != nil {
		return nil, err
	}

	const querySQL = `
		SELECT
			id, page_id, revision_number, title, meta_description,
			content_markdown_enc, rendered_html_enc, content_sha384, showcase_config,
			status, requires_operator_review, change_summary_enc, author_user_id, service_version, created_at
		FROM website.page_revisions
		WHERE page_id = $1
		ORDER BY revision_number DESC
	`
	rows, err := r.pool.Query(ctx, querySQL, pageID)
	if err != nil {
		return nil, fmt.Errorf("query website.page_revisions: %w", mapPGError(err))
	}
	defer rows.Close()

	var revisions []domain.PageRevision
	for rows.Next() {
		rev, scanErr := r.scanAndOpenRevision(ctx, rows)
		if scanErr != nil {
			return nil, scanErr
		}
		revisions = append(revisions, rev)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate website.page_revisions: %w", err)
	}
	return revisions, nil
}

// GetPageRevision returns a single decrypted revision and its owning [domain.StaticPage]
// metadata for (pageID, revisionID).
func (r *PageRepository) GetPageRevision(ctx context.Context, pageID, revisionID uuid.UUID) (domain.StaticPage, domain.PageRevision, error) {
	if r == nil || r.pool == nil || r.keyRing == nil {
		return domain.StaticPage{}, domain.PageRevision{}, fmt.Errorf("%w: page repository is not initialized", domain.ErrFailedPrecondition)
	}
	page, err := r.loadPageByID(ctx, r.pool, pageID, false)
	if err != nil {
		return domain.StaticPage{}, domain.PageRevision{}, err
	}
	const querySQL = `
		SELECT
			id, page_id, revision_number, title, meta_description,
			content_markdown_enc, rendered_html_enc, content_sha384, showcase_config,
			status, requires_operator_review, change_summary_enc, author_user_id, service_version, created_at
		FROM website.page_revisions
		WHERE page_id = $1 AND id = $2
	`
	rev, err := r.scanAndOpenRevision(ctx, r.pool.QueryRow(ctx, querySQL, pageID, revisionID))
	if err != nil {
		return domain.StaticPage{}, domain.PageRevision{}, err
	}
	return page, rev, nil
}

// CreateCustomPage inserts a new CUSTOM_STATIC page, its non-empty RBAC role
// allow-list, and its initial encrypted DRAFT revision 1 atomically.
func (r *PageRepository) CreateCustomPage(ctx context.Context, params CreateCustomPageParams) (domain.StaticPage, domain.PageRevision, error) {
	if r == nil || r.pool == nil || r.keyRing == nil {
		return domain.StaticPage{}, domain.PageRevision{}, fmt.Errorf("%w: page repository is not initialized", domain.ErrFailedPrecondition)
	}

	var (
		outPage domain.StaticPage
		outRev  domain.PageRevision
	)

	err := withTx(ctx, r.pool, pgx.ReadCommitted, func(txCtx context.Context, tx pgx.Tx) error {
		pageID, idErr := uuid.NewV7()
		if idErr != nil {
			return fmt.Errorf("generate page uuidv7: %w", idErr)
		}
		const insertPageSQL = `
			INSERT INTO website.pages (id, slug, page_type, locale, version)
			VALUES ($1, $2, 'CUSTOM_STATIC', $3, 1)
			RETURNING id, slug, page_type, locale, is_system_page, access_scope, version, NULL::uuid, created_at, updated_at
		`
		page, scanErr := scanStaticPageRow(tx.QueryRow(txCtx, insertPageSQL, pageID, params.Slug, params.Locale))
		if scanErr != nil {
			return mapPGError(scanErr)
		}
		if err := replaceAllowedRoles(txCtx, tx, page.ID, params.AllowedRoles); err != nil {
			return err
		}
		page.AllowedRoles = append([]domain.Role(nil), params.AllowedRoles...)

		revID, revIDErr := uuid.NewV7()
		if revIDErr != nil {
			return fmt.Errorf("generate revision uuidv7: %w", revIDErr)
		}
		rev, insErr := r.insertRevision(txCtx, tx, revID, page.ID, 1, params.Title, params.MetaDescription, params.ContentMarkdown, params.RenderedHTML, params.ContentSHA384, params.ShowcaseConfig, domain.PageRevisionStatusDraft, false, params.ChangeSummary, params.AuthorUserID, params.ServiceVersion)
		if insErr != nil {
			return insErr
		}
		outPage = page
		outRev = rev
		return nil
	})
	if err != nil {
		return domain.StaticPage{}, domain.PageRevision{}, err
	}
	return outPage, outRev, nil
}

// SavePageDraft creates or updates an unpublished DRAFT revision under
// optimistic concurrency control against website.pages.version.
func (r *PageRepository) SavePageDraft(ctx context.Context, params SavePageDraftParams) (domain.StaticPage, domain.PageRevision, error) {
	if r == nil || r.pool == nil || r.keyRing == nil {
		return domain.StaticPage{}, domain.PageRevision{}, fmt.Errorf("%w: page repository is not initialized", domain.ErrFailedPrecondition)
	}

	var (
		outPage domain.StaticPage
		outRev  domain.PageRevision
	)

	err := withTx(ctx, r.pool, pgx.ReadCommitted, func(txCtx context.Context, tx pgx.Tx) error {
		page, loadErr := r.loadPageByID(txCtx, tx, params.PageID, true)
		if loadErr != nil {
			return loadErr
		}
		if page.Version != params.ExpectedVersion {
			return fmt.Errorf("%w: expected version %d, current version %d", domain.ErrVersionConflict, params.ExpectedVersion, page.Version)
		}

		if err := domain.ValidateShowcaseConfig(page.AccessScope, params.ShowcaseConfig); err != nil {
			return err
		}
		if page.IsSystemPage {
			if len(params.AllowedRoles) > 0 {
				return fmt.Errorf("%w: PUBLIC system pages cannot define allowed_roles", domain.ErrProtectedSystemPage)
			}
		} else if len(params.AllowedRoles) > 0 {
			validatedRoles, roleErr := domain.ValidateAllowedRoles(page.PageType, params.AllowedRoles, true)
			if roleErr != nil {
				return roleErr
			}
			if err := replaceAllowedRoles(txCtx, tx, page.ID, validatedRoles); err != nil {
				return err
			}
			page.AllowedRoles = validatedRoles
		}

		if params.DraftRevisionID != nil {
			rev, updateErr := r.updateExistingDraftRevision(txCtx, tx, page.ID, *params.DraftRevisionID, params)
			if updateErr != nil {
				return updateErr
			}
			outRev = rev
		} else {
			var nextNum int32
			if err := tx.QueryRow(txCtx, `SELECT COALESCE(MAX(revision_number), 0) + 1 FROM website.page_revisions WHERE page_id = $1`, page.ID).Scan(&nextNum); err != nil {
				return fmt.Errorf("compute next revision_number: %w", mapPGError(err))
			}
			revID, revIDErr := uuid.NewV7()
			if revIDErr != nil {
				return fmt.Errorf("generate revision uuidv7: %w", revIDErr)
			}
			rev, insErr := r.insertRevision(txCtx, tx, revID, page.ID, nextNum, params.Title, params.MetaDescription, params.ContentMarkdown, params.RenderedHTML, params.ContentSHA384, params.ShowcaseConfig, domain.PageRevisionStatusDraft, false, params.ChangeSummary, params.AuthorUserID, params.ServiceVersion)
			if insErr != nil {
				return insErr
			}
			outRev = rev
		}

		updatedPage, bumpErr := bumpPageVersion(txCtx, tx, page.ID)
		if bumpErr != nil {
			return bumpErr
		}
		updatedPage.AllowedRoles = page.AllowedRoles
		updatedPage.PublishedRevisionID = page.PublishedRevisionID
		outPage = updatedPage
		return nil
	})
	if err != nil {
		return domain.StaticPage{}, domain.PageRevision{}, err
	}
	return outPage, outRev, nil
}

// PublishPageRevision seals a DRAFT revision as permanently immutable
// PUBLISHED, updates website.page_publications, increments website.pages.version,
// and writes the transactional outbox event inside one PostgreSQL transaction.
func (r *PageRepository) PublishPageRevision(ctx context.Context, params PublishPageRevisionParams) (domain.PageView, error) {
	if r == nil || r.pool == nil || r.keyRing == nil {
		return domain.PageView{}, fmt.Errorf("%w: page repository is not initialized", domain.ErrFailedPrecondition)
	}

	var outView domain.PageView
	err := withTx(ctx, r.pool, pgx.ReadCommitted, func(txCtx context.Context, tx pgx.Tx) error {
		page, loadErr := r.loadPageByID(txCtx, tx, params.PageID, true)
		if loadErr != nil {
			return loadErr
		}
		if page.Version != params.ExpectedVersion {
			return fmt.Errorf("%w: expected version %d, current version %d", domain.ErrVersionConflict, params.ExpectedVersion, page.Version)
		}
		if !page.IsSystemPage && len(page.AllowedRoles) == 0 {
			return fmt.Errorf("%w: CUSTOM_STATIC page requires at least one allowed role before publication", domain.ErrFailedPrecondition)
		}

		rev, revErr := r.loadRevisionForUpdate(txCtx, tx, params.PageID, params.RevisionID)
		if revErr != nil {
			return revErr
		}
		if rev.Status != domain.PageRevisionStatusDraft {
			return fmt.Errorf("%w: only DRAFT revisions can be published (use RollbackPage for PUBLISHED revisions)", domain.ErrImmutableRevision)
		}

		const sealRevSQL = `
			UPDATE website.page_revisions
			SET status = 'PUBLISHED'
			WHERE page_id = $1 AND id = $2
		`
		if _, err := tx.Exec(txCtx, sealRevSQL, params.PageID, params.RevisionID); err != nil {
			return fmt.Errorf("seal revision PUBLISHED: %w", mapPGError(err))
		}
		rev.Status = domain.PageRevisionStatusPublished

		var publishedAt time.Time
		const upsertPubSQL = `
			INSERT INTO website.page_publications (page_id, published_revision_id, published_by_user_id)
			VALUES ($1, $2, $3)
			ON CONFLICT (page_id) DO UPDATE SET
				published_revision_id = EXCLUDED.published_revision_id,
				published_by_user_id  = EXCLUDED.published_by_user_id,
				published_at          = now(),
				updated_at            = now()
			RETURNING published_at
		`
		if err := tx.QueryRow(txCtx, upsertPubSQL, params.PageID, params.RevisionID, params.PublishedByUserID).Scan(&publishedAt); err != nil {
			return fmt.Errorf("upsert website.page_publications: %w", mapPGError(err))
		}

		updatedPage, bumpErr := bumpPageVersion(txCtx, tx, params.PageID)
		if bumpErr != nil {
			return bumpErr
		}
		updatedPage.AllowedRoles = page.AllowedRoles
		revIDCopy := rev.ID
		updatedPage.PublishedRevisionID = &revIDCopy

		if params.BuildOutbox != nil && r.outbox != nil {
			ev, buildErr := params.BuildOutbox(updatedPage, rev, page.PublishedRevisionID, publishedAt)
			if buildErr != nil {
				return buildErr
			}
			if _, enqErr := r.outbox.enqueue(txCtx, tx, ev); enqErr != nil {
				return enqErr
			}
		}

		outView = domain.PageView{
			Page:              updatedPage,
			Revision:          rev,
			ETag:              domain.FormatStrongETag(rev.ContentSHA384, rev.RevisionNumber),
			ContentSHA384:     rev.ContentSHA384,
			PublishedAt:       publishedAt,
			PublishedByUserID: params.PublishedByUserID,
		}
		return nil
	})
	if err != nil {
		return domain.PageView{}, err
	}
	return outView, nil
}

// RollbackPage switches website.page_publications back to an earlier
// immutable PUBLISHED revision without mutating website.page_revisions rows.
func (r *PageRepository) RollbackPage(ctx context.Context, params RollbackPageParams) (domain.PageView, error) {
	if r == nil || r.pool == nil || r.keyRing == nil {
		return domain.PageView{}, fmt.Errorf("%w: page repository is not initialized", domain.ErrFailedPrecondition)
	}

	var outView domain.PageView
	err := withTx(ctx, r.pool, pgx.ReadCommitted, func(txCtx context.Context, tx pgx.Tx) error {
		page, loadErr := r.loadPageByID(txCtx, tx, params.PageID, true)
		if loadErr != nil {
			return loadErr
		}
		if page.Version != params.ExpectedVersion {
			return fmt.Errorf("%w: expected version %d, current version %d", domain.ErrVersionConflict, params.ExpectedVersion, page.Version)
		}

		var prevRevID uuid.UUID
		if err := tx.QueryRow(txCtx, `SELECT published_revision_id FROM website.page_publications WHERE page_id = $1 FOR UPDATE`, params.PageID).Scan(&prevRevID); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return fmt.Errorf("%w: page has no active publication to roll back", domain.ErrFailedPrecondition)
			}
			return mapPGError(err)
		}
		if prevRevID == params.TargetRevisionID {
			return fmt.Errorf("%w: target revision %s is already published", domain.ErrFailedPrecondition, params.TargetRevisionID)
		}

		targetRev, revErr := r.loadRevisionForUpdate(txCtx, tx, params.PageID, params.TargetRevisionID)
		if revErr != nil {
			return revErr
		}
		if targetRev.Status != domain.PageRevisionStatusPublished {
			return fmt.Errorf("%w: rollback target revision must have status PUBLISHED", domain.ErrFailedPrecondition)
		}

		var publishedAt time.Time
		const updatePubSQL = `
			UPDATE website.page_publications
			SET published_revision_id = $2,
			    published_by_user_id  = $3,
			    published_at          = now(),
			    updated_at            = now()
			WHERE page_id = $1
			RETURNING published_at
		`
		if err := tx.QueryRow(txCtx, updatePubSQL, params.PageID, params.TargetRevisionID, params.PublishedByUserID).Scan(&publishedAt); err != nil {
			return fmt.Errorf("rollback website.page_publications: %w", mapPGError(err))
		}

		updatedPage, bumpErr := bumpPageVersion(txCtx, tx, params.PageID)
		if bumpErr != nil {
			return bumpErr
		}
		updatedPage.AllowedRoles = page.AllowedRoles
		targetCopy := targetRev.ID
		updatedPage.PublishedRevisionID = &targetCopy

		if params.BuildOutbox != nil && r.outbox != nil {
			ev, buildErr := params.BuildOutbox(updatedPage, targetRev, &prevRevID, publishedAt)
			if buildErr != nil {
				return buildErr
			}
			if _, enqErr := r.outbox.enqueue(txCtx, tx, ev); enqErr != nil {
				return enqErr
			}
		}

		outView = domain.PageView{
			Page:              updatedPage,
			Revision:          targetRev,
			ETag:              domain.FormatStrongETag(targetRev.ContentSHA384, targetRev.RevisionNumber),
			ContentSHA384:     targetRev.ContentSHA384,
			PublishedAt:       publishedAt,
			PublishedByUserID: params.PublishedByUserID,
		}
		return nil
	})
	if err != nil {
		return domain.PageView{}, err
	}
	return outView, nil
}

// UnpublishCustomPage removes website.page_publications for a CUSTOM_STATIC
// page while preserving revision history. Protected public system pages are
// rejected unconditionally at both service and DB trigger levels.
func (r *PageRepository) UnpublishCustomPage(ctx context.Context, pageID uuid.UUID, expectedVersion int64) (domain.StaticPage, error) {
	if r == nil || r.pool == nil {
		return domain.StaticPage{}, fmt.Errorf("%w: page repository is not initialized", domain.ErrFailedPrecondition)
	}

	var outPage domain.StaticPage
	err := withTx(ctx, r.pool, pgx.ReadCommitted, func(txCtx context.Context, tx pgx.Tx) error {
		page, loadErr := r.loadPageByID(txCtx, tx, pageID, true)
		if loadErr != nil {
			return loadErr
		}
		if page.IsSystemPage {
			return fmt.Errorf("%w: protected system page %q cannot be unpublished", domain.ErrProtectedSystemPage, page.Slug)
		}
		if page.Version != expectedVersion {
			return fmt.Errorf("%w: expected version %d, current version %d", domain.ErrVersionConflict, expectedVersion, page.Version)
		}

		tag, delErr := tx.Exec(txCtx, `DELETE FROM website.page_publications WHERE page_id = $1`, pageID)
		if delErr != nil {
			return mapPGError(delErr)
		}
		if tag.RowsAffected() == 0 {
			return fmt.Errorf("%w: custom page %s is not currently published", domain.ErrFailedPrecondition, pageID)
		}

		updatedPage, bumpErr := bumpPageVersion(txCtx, tx, pageID)
		if bumpErr != nil {
			return bumpErr
		}
		updatedPage.AllowedRoles = page.AllowedRoles
		updatedPage.PublishedRevisionID = nil
		outPage = updatedPage
		return nil
	})
	if err != nil {
		return domain.StaticPage{}, err
	}
	return outPage, nil
}

// SeedBootstrapPage idempotently seeds a first-run page and initial revision 1
// (never overwriting existing pages, custom RBAC roles, or operator-published
// revisions). Returns true when revision 1 was newly created.
func (r *PageRepository) SeedBootstrapPage(ctx context.Context, seed BootstrapPageSeed) (bool, error) {
	if r == nil || r.pool == nil || r.keyRing == nil {
		return false, fmt.Errorf("%w: page repository is not initialized", domain.ErrFailedPrecondition)
	}

	var created bool
	err := withTx(ctx, r.pool, pgx.ReadCommitted, func(txCtx context.Context, tx pgx.Tx) error {
		pageID, idErr := uuid.NewV7()
		if idErr != nil {
			return fmt.Errorf("generate seed page uuidv7: %w", idErr)
		}
		const upsertPageSQL = `
			INSERT INTO website.pages (id, slug, page_type, locale, version)
			VALUES ($1, $2, $3, $4, 1)
			ON CONFLICT (slug, locale) DO SELECT
			RETURNING id, slug, page_type, locale, is_system_page, access_scope, version, NULL::uuid, created_at, updated_at
		`
		page, scanErr := scanStaticPageRow(tx.QueryRow(txCtx, upsertPageSQL, pageID, seed.Slug, seed.PageType.String(), seed.Locale))
		if scanErr != nil {
			return mapPGError(scanErr)
		}
		if page.PageType != seed.PageType {
			return fmt.Errorf("%w: existing page (%s, %s) has page_type %s, expected %s", domain.ErrFailedPrecondition, seed.Slug, seed.Locale, page.PageType, seed.PageType)
		}

		// Lock the page row so concurrent bootstrap executions serialize cleanly.
		if _, lockErr := r.loadPageByID(txCtx, tx, page.ID, true); lockErr != nil {
			return lockErr
		}

		var hasRevisions bool
		if err := tx.QueryRow(txCtx, `SELECT EXISTS (SELECT 1 FROM website.page_revisions WHERE page_id = $1)`, page.ID).Scan(&hasRevisions); err != nil {
			return fmt.Errorf("check existing revisions for seed page %s: %w", page.Slug, mapPGError(err))
		}
		if hasRevisions {
			return nil
		}

		if seed.PageType == domain.PageTypeCustomStatic && len(seed.AllowedRoles) > 0 {
			for _, role := range seed.AllowedRoles {
				if _, roleErr := tx.Exec(
					txCtx,
					`INSERT INTO website.page_allowed_roles (page_id, role_code) VALUES ($1, $2) ON CONFLICT (page_id, role_code) DO NOTHING`,
					page.ID,
					role.String(),
				); roleErr != nil {
					return fmt.Errorf("seed allowed_roles for %s: %w", page.Slug, mapPGError(roleErr))
				}
			}
		}

		revID, revIDErr := uuid.NewV7()
		if revIDErr != nil {
			return fmt.Errorf("generate seed revision uuidv7: %w", revIDErr)
		}
		rev, insErr := r.insertRevision(
			txCtx,
			tx,
			revID,
			page.ID,
			1,
			seed.Title,
			seed.MetaDescription,
			seed.ContentMarkdown,
			seed.RenderedHTML,
			seed.ContentSHA384,
			seed.ShowcaseConfig,
			domain.PageRevisionStatusPublished,
			seed.RequiresOperatorReview,
			seed.ChangeSummary,
			domain.BootstrapSystemAuthorID,
			seed.ServiceVersion,
		)
		if insErr != nil {
			return insErr
		}

		const insertPubSQL = `
			INSERT INTO website.page_publications (page_id, published_revision_id, published_by_user_id)
			VALUES ($1, $2, $3)
			ON CONFLICT (page_id) DO NOTHING
		`
		if _, pubErr := tx.Exec(txCtx, insertPubSQL, page.ID, rev.ID, domain.BootstrapSystemAuthorID); pubErr != nil {
			return fmt.Errorf("seed page_publications for %s: %w", page.Slug, mapPGError(pubErr))
		}

		created = true
		return nil
	})
	if err != nil {
		return false, err
	}
	return created, nil
}

// CollectUserDataExport gathers sanitized non-secret authored revisions and
// publications associated with userID for GDPR Art. 15 / Art. 20 portability.
func (r *PageRepository) CollectUserDataExport(ctx context.Context, userID uuid.UserID) (domain.UserDataExportSection, error) {
	if r == nil || r.pool == nil {
		return domain.UserDataExportSection{}, fmt.Errorf("%w: page repository is not initialized", domain.ErrFailedPrecondition)
	}

	var out domain.UserDataExportSection

	const revSQL = `
		SELECT p.id, p.slug, p.locale, p.page_type, r.id, r.revision_number, r.title, r.status, r.created_at
		FROM website.page_revisions AS r
		INNER JOIN website.pages AS p ON p.id = r.page_id
		WHERE r.author_user_id = $1
		ORDER BY r.created_at ASC, r.id ASC
	`
	revRows, err := r.pool.Query(ctx, revSQL, userID.UUID())
	if err != nil {
		return domain.UserDataExportSection{}, fmt.Errorf("query authored revisions for gdpr export: %w", mapPGError(err))
	}
	defer revRows.Close()

	for revRows.Next() {
		var (
			pID, rID uuid.UUID
			item     domain.ExportedRevisionSummary
		)
		if scanErr := revRows.Scan(&pID, &item.Slug, &item.Locale, &item.PageType, &rID, &item.RevisionNumber, &item.Title, &item.Status, &item.CreatedAt); scanErr != nil {
			return domain.UserDataExportSection{}, fmt.Errorf("scan authored revision export row: %w", scanErr)
		}
		item.PageID = pID.String()
		item.RevisionID = rID.String()
		out.AuthoredRevisions = append(out.AuthoredRevisions, item)
	}
	if revRowsErr := revRows.Err(); revRowsErr != nil {
		return domain.UserDataExportSection{}, fmt.Errorf("iterate authored revision export rows: %w", revRowsErr)
	}

	const pubSQL = `
		SELECT p.id, p.slug, p.locale, pub.published_revision_id, pub.published_at
		FROM website.page_publications AS pub
		INNER JOIN website.pages AS p ON p.id = pub.page_id
		WHERE pub.published_by_user_id = $1
		ORDER BY pub.published_at ASC, p.id ASC
	`
	pubRows, err := r.pool.Query(ctx, pubSQL, userID.UUID())
	if err != nil {
		return domain.UserDataExportSection{}, fmt.Errorf("query publications for gdpr export: %w", mapPGError(err))
	}
	defer pubRows.Close()

	for pubRows.Next() {
		var (
			pID, rID uuid.UUID
			item     domain.ExportedPublicationSummary
		)
		if scanErr := pubRows.Scan(&pID, &item.Slug, &item.Locale, &rID, &item.PublishedAt); scanErr != nil {
			return domain.UserDataExportSection{}, fmt.Errorf("scan publication export row: %w", scanErr)
		}
		item.PageID = pID.String()
		item.PublishedRevisionID = rID.String()
		out.Publications = append(out.Publications, item)
	}
	if err := pubRows.Err(); err != nil {
		return domain.UserDataExportSection{}, fmt.Errorf("iterate publication export rows: %w", err)
	}

	return out, nil
}

// ScrubDraftRevisionsForErasedUser detaches any unpublished DRAFT revisions
// authored by userID to [domain.BootstrapSystemAuthorID] and clears personal
// change summaries while preserving immutable PUBLISHED records (ADR-0025).
func (r *PageRepository) ScrubDraftRevisionsForErasedUser(ctx context.Context, userID uuid.UserID) (int64, error) {
	if r == nil || r.pool == nil || r.keyRing == nil {
		return 0, fmt.Errorf("%w: page repository is not initialized", domain.ErrFailedPrecondition)
	}

	var scrubbed int64
	err := withTx(ctx, r.pool, pgx.ReadCommitted, func(txCtx context.Context, tx pgx.Tx) error {
		rows, err := tx.Query(
			txCtx,
			`SELECT id FROM website.page_revisions WHERE author_user_id = $1 AND status = 'DRAFT' FOR UPDATE`,
			userID.UUID(),
		)
		if err != nil {
			return fmt.Errorf("query draft revisions for erasure scrub: %w", mapPGError(err))
		}
		var draftIDs []uuid.UUID
		for rows.Next() {
			var id uuid.UUID
			if scanErr := rows.Scan(&id); scanErr != nil {
				rows.Close()
				return fmt.Errorf("scan draft revision id: %w", scanErr)
			}
			draftIDs = append(draftIDs, id)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return fmt.Errorf("iterate draft revisions: %w", err)
		}
		rows.Close()

		for _, draftID := range draftIDs {
			sumEnc, sealErr := r.keyRing.Seal(txCtx, crypto.ColumnAAD(schemaName, pageRevisionsTableName, pageChangeSummaryColumn, draftID.String()), []byte("[erased]"))
			if sealErr != nil {
				return fmt.Errorf("seal erased draft summary: %w", sealErr)
			}
			if _, updErr := tx.Exec(
				txCtx,
				`UPDATE website.page_revisions SET author_user_id = $2, change_summary_enc = $3 WHERE id = $1 AND status = 'DRAFT'`,
				draftID,
				domain.BootstrapSystemAuthorID.UUID(),
				sumEnc,
			); updErr != nil {
				return fmt.Errorf("scrub draft revision %s: %w", draftID, mapPGError(updErr))
			}
			scrubbed++
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return scrubbed, nil
}

func (r *PageRepository) loadPageByID(ctx context.Context, db DBTX, pageID uuid.UUID, forUpdate bool) (domain.StaticPage, error) {
	query := `
		SELECT
			p.id, p.slug, p.page_type, p.locale, p.is_system_page, p.access_scope,
			p.version, pub.published_revision_id, p.created_at, p.updated_at
		FROM website.pages AS p
		LEFT JOIN website.page_publications AS pub ON pub.page_id = p.id
		WHERE p.id = $1
	`
	if forUpdate {
		query += ` FOR UPDATE OF p`
	}
	page, err := scanStaticPageRow(db.QueryRow(ctx, query, pageID))
	if err != nil {
		return domain.StaticPage{}, mapPGError(err)
	}
	if !page.IsSystemPage {
		roles, roleErr := r.loadAllowedRoles(ctx, db, page.ID)
		if roleErr != nil {
			return domain.StaticPage{}, roleErr
		}
		page.AllowedRoles = roles
	}
	return page, nil
}

func (r *PageRepository) loadAllowedRoles(ctx context.Context, db DBTX, pageID uuid.UUID) ([]domain.Role, error) {
	rows, err := db.Query(ctx, `SELECT role_code FROM website.page_allowed_roles WHERE page_id = $1 ORDER BY role_code ASC`, pageID)
	if err != nil {
		return nil, fmt.Errorf("query website.page_allowed_roles: %w", mapPGError(err))
	}
	defer rows.Close()

	var roles []domain.Role
	for rows.Next() {
		var raw string
		if scanErr := rows.Scan(&raw); scanErr != nil {
			return nil, fmt.Errorf("scan page_allowed_roles: %w", scanErr)
		}
		role, parseErr := domain.ParseRole(raw)
		if parseErr != nil {
			return nil, parseErr
		}
		roles = append(roles, role)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate page_allowed_roles: %w", err)
	}
	return roles, nil
}

func (r *PageRepository) loadRevisionForUpdate(ctx context.Context, db DBTX, pageID, revID uuid.UUID) (domain.PageRevision, error) {
	const querySQL = `
		SELECT
			id, page_id, revision_number, title, meta_description,
			content_markdown_enc, rendered_html_enc, content_sha384, showcase_config,
			status, requires_operator_review, change_summary_enc, author_user_id, service_version, created_at
		FROM website.page_revisions
		WHERE page_id = $1 AND id = $2
		FOR UPDATE
	`
	return r.scanAndOpenRevision(ctx, db.QueryRow(ctx, querySQL, pageID, revID))
}

func (r *PageRepository) updateExistingDraftRevision(
	ctx context.Context,
	db DBTX,
	pageID uuid.UUID,
	draftID uuid.UUID,
	params SavePageDraftParams,
) (domain.PageRevision, error) {
	existing, err := r.loadRevisionForUpdate(ctx, db, pageID, draftID)
	if err != nil {
		return domain.PageRevision{}, err
	}
	if existing.Status != domain.PageRevisionStatusDraft {
		return domain.PageRevision{}, fmt.Errorf("%w: revision %s is already PUBLISHED and cannot be modified", domain.ErrImmutableRevision, draftID)
	}

	mdEnc, htmlEnc, sumEnc, showcaseJSON, err := r.sealRevisionColumns(ctx, draftID, params.ContentMarkdown, params.RenderedHTML, params.ChangeSummary, params.ShowcaseConfig)
	if err != nil {
		return domain.PageRevision{}, err
	}

	const updateSQL = `
		UPDATE website.page_revisions
		SET title                    = $3,
		    meta_description         = $4,
		    content_markdown_enc     = $5,
		    rendered_html_enc        = $6,
		    content_sha384           = $7,
		    showcase_config          = $8,
		    requires_operator_review = false,
		    change_summary_enc       = $9,
		    author_user_id           = $10,
		    service_version          = $11
		WHERE page_id = $1 AND id = $2 AND status = 'DRAFT'
		RETURNING created_at
	`
	var createdAt time.Time
	if err := db.QueryRow(
		ctx,
		updateSQL,
		pageID,
		draftID,
		params.Title,
		params.MetaDescription,
		mdEnc,
		htmlEnc,
		params.ContentSHA384,
		showcaseJSON,
		sumEnc,
		params.AuthorUserID.UUID(),
		params.ServiceVersion,
	).Scan(&createdAt); err != nil {
		return domain.PageRevision{}, fmt.Errorf("update website.page_revisions draft: %w", mapPGError(err))
	}

	return domain.PageRevision{
		ID:                     draftID,
		PageID:                 pageID,
		RevisionNumber:         existing.RevisionNumber,
		Title:                  params.Title,
		MetaDescription:        params.MetaDescription,
		ContentMarkdown:        params.ContentMarkdown,
		RenderedHTML:           params.RenderedHTML,
		ContentSHA384:          params.ContentSHA384,
		ShowcaseConfig:         params.ShowcaseConfig,
		Status:                 domain.PageRevisionStatusDraft,
		RequiresOperatorReview: false,
		ChangeSummary:          params.ChangeSummary,
		AuthorUserID:           params.AuthorUserID,
		ServiceVersion:         params.ServiceVersion,
		CreatedAt:              createdAt,
	}, nil
}

func (r *PageRepository) insertRevision(
	ctx context.Context,
	db DBTX,
	revID uuid.UUID,
	pageID uuid.UUID,
	revisionNumber int32,
	title string,
	metaDescription string,
	contentMarkdown string,
	renderedHTML string,
	contentSHA384 string,
	showcaseConfig map[string]any,
	status domain.PageRevisionStatus,
	requiresReview bool,
	changeSummary string,
	authorUserID uuid.UserID,
	serviceVersion string,
) (domain.PageRevision, error) {
	mdEnc, htmlEnc, sumEnc, showcaseJSON, err := r.sealRevisionColumns(ctx, revID, contentMarkdown, renderedHTML, changeSummary, showcaseConfig)
	if err != nil {
		return domain.PageRevision{}, err
	}

	const insertSQL = `
		INSERT INTO website.page_revisions (
			id, page_id, revision_number, title, meta_description,
			content_markdown_enc, rendered_html_enc, content_sha384, showcase_config,
			status, requires_operator_review, change_summary_enc, author_user_id, service_version
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14)
		RETURNING created_at
	`
	var createdAt time.Time
	if err := db.QueryRow(
		ctx,
		insertSQL,
		revID,
		pageID,
		revisionNumber,
		title,
		metaDescription,
		mdEnc,
		htmlEnc,
		contentSHA384,
		showcaseJSON,
		status.String(),
		requiresReview,
		sumEnc,
		authorUserID.UUID(),
		serviceVersion,
	).Scan(&createdAt); err != nil {
		return domain.PageRevision{}, fmt.Errorf("insert website.page_revisions: %w", mapPGError(err))
	}

	return domain.PageRevision{
		ID:                     revID,
		PageID:                 pageID,
		RevisionNumber:         revisionNumber,
		Title:                  title,
		MetaDescription:        metaDescription,
		ContentMarkdown:        contentMarkdown,
		RenderedHTML:           renderedHTML,
		ContentSHA384:          contentSHA384,
		ShowcaseConfig:         showcaseConfig,
		Status:                 status,
		RequiresOperatorReview: requiresReview,
		ChangeSummary:          changeSummary,
		AuthorUserID:           authorUserID,
		ServiceVersion:         serviceVersion,
		CreatedAt:              createdAt,
	}, nil
}

func (r *PageRepository) sealRevisionColumns(
	ctx context.Context,
	revID uuid.UUID,
	markdown string,
	renderedHTML string,
	changeSummary string,
	showcase map[string]any,
) ([]byte, []byte, []byte, []byte, error) {
	rowID := revID.String()
	mdEnc, err := r.keyRing.Seal(ctx, crypto.ColumnAAD(schemaName, pageRevisionsTableName, pageMarkdownColumn, rowID), []byte(markdown))
	if err != nil {
		return nil, nil, nil, nil, fmt.Errorf("seal content_markdown_enc: %w", err)
	}
	htmlEnc, err := r.keyRing.Seal(ctx, crypto.ColumnAAD(schemaName, pageRevisionsTableName, pageRenderedHTMLColumn, rowID), []byte(renderedHTML))
	if err != nil {
		return nil, nil, nil, nil, fmt.Errorf("seal rendered_html_enc: %w", err)
	}
	sumEnc, err := r.keyRing.Seal(ctx, crypto.ColumnAAD(schemaName, pageRevisionsTableName, pageChangeSummaryColumn, rowID), []byte(changeSummary))
	if err != nil {
		return nil, nil, nil, nil, fmt.Errorf("seal change_summary_enc: %w", err)
	}

	showcaseJSON := []byte(`{}`)
	if len(showcase) > 0 {
		raw, marshalErr := json.Marshal(showcase)
		if marshalErr != nil {
			return nil, nil, nil, nil, fmt.Errorf("marshal showcase_config: %w", marshalErr)
		}
		ptrs := presentJSONPointers(showcase, sensitiveShowcasePointers)
		if len(ptrs) > 0 {
			sealedDoc, sealErr := crypto.SealJSONDocument(
				ctx,
				r.keyRing,
				crypto.ColumnAAD(schemaName, pageRevisionsTableName, pageShowcaseConfigColumn, rowID),
				raw,
				ptrs...,
			)
			if sealErr != nil {
				return nil, nil, nil, nil, fmt.Errorf("seal showcase_config _ppenc fields: %w", sealErr)
			}
			raw = sealedDoc
		}
		showcaseJSON = raw
	}
	return mdEnc, htmlEnc, sumEnc, showcaseJSON, nil
}

func (r *PageRepository) openRevisionColumns(
	ctx context.Context,
	revID uuid.UUID,
	mdEnc []byte,
	htmlEnc []byte,
	sumEnc []byte,
	showcaseRaw []byte,
) (string, string, string, map[string]any, error) {
	rowID := revID.String()
	mdPlain, err := r.keyRing.Open(ctx, crypto.ColumnAAD(schemaName, pageRevisionsTableName, pageMarkdownColumn, rowID), mdEnc)
	if err != nil {
		return "", "", "", nil, fmt.Errorf("open content_markdown_enc for revision %s: %w", rowID, err)
	}
	htmlPlain, err := r.keyRing.Open(ctx, crypto.ColumnAAD(schemaName, pageRevisionsTableName, pageRenderedHTMLColumn, rowID), htmlEnc)
	if err != nil {
		return "", "", "", nil, fmt.Errorf("open rendered_html_enc for revision %s: %w", rowID, err)
	}
	sumPlain, err := r.keyRing.Open(ctx, crypto.ColumnAAD(schemaName, pageRevisionsTableName, pageChangeSummaryColumn, rowID), sumEnc)
	if err != nil {
		return "", "", "", nil, fmt.Errorf("open change_summary_enc for revision %s: %w", rowID, err)
	}

	var showcase map[string]any
	if len(showcaseRaw) > 0 && strings.TrimSpace(string(showcaseRaw)) != "{}" {
		if err := json.Unmarshal(showcaseRaw, &showcase); err != nil {
			return "", "", "", nil, fmt.Errorf("decode showcase_config for revision %s: %w", rowID, err)
		}
		ptrs := presentEncryptedJSONPointers(showcase, sensitiveShowcasePointers)
		if len(ptrs) > 0 {
			openedDoc, openErr := crypto.OpenJSONDocument(
				ctx,
				r.keyRing,
				crypto.ColumnAAD(schemaName, pageRevisionsTableName, pageShowcaseConfigColumn, rowID),
				showcaseRaw,
				ptrs...,
			)
			if openErr != nil {
				return "", "", "", nil, fmt.Errorf("open showcase_config _ppenc fields for revision %s: %w", rowID, openErr)
			}
			showcase = nil
			if err := json.Unmarshal(openedDoc, &showcase); err != nil {
				return "", "", "", nil, fmt.Errorf("decode decrypted showcase_config for revision %s: %w", rowID, err)
			}
		}
	}
	return string(mdPlain), string(htmlPlain), string(sumPlain), showcase, nil
}

func presentJSONPointers(doc map[string]any, candidates []string) []string {
	var found []string
	for _, ptr := range candidates {
		key := strings.TrimPrefix(ptr, "/")
		if _, ok := doc[key]; ok {
			found = append(found, ptr)
		}
	}
	return found
}

func presentEncryptedJSONPointers(doc map[string]any, candidates []string) []string {
	var found []string
	for _, ptr := range candidates {
		key := strings.TrimPrefix(ptr, "/")
		val, ok := doc[key]
		if !ok {
			continue
		}
		if obj, isObj := val.(map[string]any); isObj {
			if _, hasEnc := obj[crypto.JSONEnvelopeKey]; hasEnc {
				found = append(found, ptr)
			}
		}
	}
	return found
}

func (r *PageRepository) scanPublishedPageView(ctx context.Context, db DBTX, query string, args ...any) (domain.PageView, error) {
	var (
		p               domain.StaticPage
		rawPageType     string
		rawScope        string
		rev             domain.PageRevision
		mdEnc           []byte
		htmlEnc         []byte
		showcaseRaw     []byte
		rawStatus       string
		sumEnc          []byte
		authorUUID      uuid.UUID
		publishedAt     time.Time
		publishedByUUID uuid.UUID
	)
	err := db.QueryRow(ctx, query, args...).Scan(
		&p.ID, &p.Slug, &rawPageType, &p.Locale, &p.IsSystemPage, &rawScope, &p.Version, &p.CreatedAt, &p.UpdatedAt,
		&rev.ID, &rev.PageID, &rev.RevisionNumber, &rev.Title, &rev.MetaDescription,
		&mdEnc, &htmlEnc, &rev.ContentSHA384, &showcaseRaw,
		&rawStatus, &rev.RequiresOperatorReview, &sumEnc, &authorUUID, &rev.ServiceVersion, &rev.CreatedAt,
		&publishedAt, &publishedByUUID,
	)
	if err != nil {
		return domain.PageView{}, mapPGError(err)
	}

	pageType, err := domain.ParsePageType(rawPageType)
	if err != nil {
		return domain.PageView{}, err
	}
	scope, err := domain.ParsePageAccessScope(rawScope)
	if err != nil {
		return domain.PageView{}, err
	}
	status, err := domain.ParsePageRevisionStatus(rawStatus)
	if err != nil {
		return domain.PageView{}, err
	}

	p.PageType = pageType
	p.AccessScope = scope
	revIDCopy := rev.ID
	p.PublishedRevisionID = &revIDCopy

	md, htmlStr, sum, showcase, err := r.openRevisionColumns(ctx, rev.ID, mdEnc, htmlEnc, sumEnc, showcaseRaw)
	if err != nil {
		return domain.PageView{}, err
	}
	authorID, err := uuid.UserIDFromUUID(authorUUID)
	if err != nil {
		return domain.PageView{}, fmt.Errorf("invalid author_user_id in page_revisions: %w", err)
	}
	publishedByID, err := uuid.UserIDFromUUID(publishedByUUID)
	if err != nil {
		return domain.PageView{}, fmt.Errorf("invalid published_by_user_id in page_publications: %w", err)
	}

	rev.Status = status
	rev.AuthorUserID = authorID
	rev.ContentMarkdown = md
	rev.RenderedHTML = htmlStr
	rev.ChangeSummary = sum
	rev.ShowcaseConfig = showcase

	return domain.PageView{
		Page:              p,
		Revision:          rev,
		ETag:              domain.FormatStrongETag(rev.ContentSHA384, rev.RevisionNumber),
		ContentSHA384:     rev.ContentSHA384,
		PublishedAt:       publishedAt,
		PublishedByUserID: publishedByID,
	}, nil
}

func (r *PageRepository) scanAndOpenRevision(ctx context.Context, scanner pgx.Row) (domain.PageRevision, error) {
	var (
		rev         domain.PageRevision
		mdEnc       []byte
		htmlEnc     []byte
		showcaseRaw []byte
		rawStatus   string
		sumEnc      []byte
		authorUUID  uuid.UUID
	)
	if err := scanner.Scan(
		&rev.ID, &rev.PageID, &rev.RevisionNumber, &rev.Title, &rev.MetaDescription,
		&mdEnc, &htmlEnc, &rev.ContentSHA384, &showcaseRaw,
		&rawStatus, &rev.RequiresOperatorReview, &sumEnc, &authorUUID, &rev.ServiceVersion, &rev.CreatedAt,
	); err != nil {
		return domain.PageRevision{}, mapPGError(err)
	}
	status, err := domain.ParsePageRevisionStatus(rawStatus)
	if err != nil {
		return domain.PageRevision{}, err
	}
	md, htmlStr, sum, showcase, err := r.openRevisionColumns(ctx, rev.ID, mdEnc, htmlEnc, sumEnc, showcaseRaw)
	if err != nil {
		return domain.PageRevision{}, err
	}
	authorID, err := uuid.UserIDFromUUID(authorUUID)
	if err != nil {
		return domain.PageRevision{}, fmt.Errorf("invalid author_user_id in page_revisions: %w", err)
	}
	rev.Status = status
	rev.AuthorUserID = authorID
	rev.ContentMarkdown = md
	rev.RenderedHTML = htmlStr
	rev.ChangeSummary = sum
	rev.ShowcaseConfig = showcase
	return rev, nil
}

func scanStaticPageRow(scanner pgx.Row) (domain.StaticPage, error) {
	var (
		p           domain.StaticPage
		rawPageType string
		rawScope    string
		pubRevID    uuid.NullUUID
	)
	if err := scanner.Scan(
		&p.ID, &p.Slug, &rawPageType, &p.Locale, &p.IsSystemPage, &rawScope,
		&p.Version, &pubRevID, &p.CreatedAt, &p.UpdatedAt,
	); err != nil {
		return domain.StaticPage{}, mapPGError(err)
	}
	pageType, err := domain.ParsePageType(rawPageType)
	if err != nil {
		return domain.StaticPage{}, err
	}
	scope, err := domain.ParsePageAccessScope(rawScope)
	if err != nil {
		return domain.StaticPage{}, err
	}
	p.PageType = pageType
	p.AccessScope = scope
	if pubRevID.Valid {
		id := pubRevID.UUID
		p.PublishedRevisionID = &id
	}
	return p, nil
}

func replaceAllowedRoles(ctx context.Context, db DBTX, pageID uuid.UUID, roles []domain.Role) error {
	if _, err := db.Exec(ctx, `DELETE FROM website.page_allowed_roles WHERE page_id = $1`, pageID); err != nil {
		return fmt.Errorf("clear website.page_allowed_roles: %w", mapPGError(err))
	}
	for _, role := range roles {
		if _, err := db.Exec(ctx, `INSERT INTO website.page_allowed_roles (page_id, role_code) VALUES ($1, $2)`, pageID, role.String()); err != nil {
			return fmt.Errorf("insert website.page_allowed_roles: %w", mapPGError(err))
		}
	}
	return nil
}

func bumpPageVersion(ctx context.Context, db DBTX, pageID uuid.UUID) (domain.StaticPage, error) {
	const sql = `
		UPDATE website.pages
		SET version    = version + 1,
		    updated_at = now()
		WHERE id = $1
		RETURNING id, slug, page_type, locale, is_system_page, access_scope, version, NULL::uuid, created_at, updated_at
	`
	return scanStaticPageRow(db.QueryRow(ctx, sql, pageID))
}
