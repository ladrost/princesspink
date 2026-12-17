// SPDX-License-Identifier: BSD-3-Clause

package domain

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/ladrost/princesspink/libs/uuid"
)

// Actor carries verified non-PII caller claims forwarded from frontend-gateway
// or internal mTLS services and verified synchronously against user-admin.
type Actor struct {
	// MFAVerifiedAt carries the latest MFA verification UTC timestamp, if set.
	MFAVerifiedAt *time.Time

	// Role is the caller's single mutually exclusive platform role.
	Role Role

	// UserID is the permanent RFC 9562 UUIDv7 of the authenticated user.
	UserID uuid.UserID

	// SessionID is the UUIDv7 of the active user_admin.sessions row.
	SessionID uuid.UUID

	// CorrelationID propagates request correlation across service boundaries.
	CorrelationID uuid.CorrelationID

	// MFAVerified reports whether MFA was satisfied for this session.
	MFAVerified bool

	// BootstrapOnboardingOnly indicates an uncompleted initial SYSTEM_ADMIN onboarding session.
	BootstrapOnboardingOnly bool
}

// StaticPage represents metadata and RBAC policy for a row in website.pages.
type StaticPage struct {
	// ID is the permanent UUIDv7 identifier of the page.
	ID uuid.UUID

	// Slug is the canonical page URL identifier ("landing", "imprint", "privacy", or custom).
	Slug string

	// PageType classifies system pages vs. CUSTOM_STATIC pages.
	PageType PageType

	// Locale identifies the BCP-47 language code (for example, "en").
	Locale string

	// IsSystemPage is true strictly for landing, imprint, and privacy.
	IsSystemPage bool

	// AccessScope is PUBLIC for system pages and AUTHENTICATED_RBAC for custom pages.
	AccessScope PageAccessScope

	// Version is the optimistic concurrency counter incremented on mutations.
	Version int64

	// AllowedRoles lists explicit roles permitted to view a CUSTOM_STATIC page.
	AllowedRoles []Role

	// PublishedRevisionID identifies the active published revision, if published.
	PublishedRevisionID *uuid.UUID

	// CreatedAt is the UTC timestamp when the page was created.
	CreatedAt time.Time

	// UpdatedAt is the UTC timestamp of the last page metadata or publication change.
	UpdatedAt time.Time
}

// PageRevision represents a single compiled and encrypted revision in
// website.page_revisions.
type PageRevision struct {
	// CreatedAt is the UTC timestamp when this revision was created.
	CreatedAt time.Time

	// ShowcaseConfig carries optional portal widget composition for authenticated pages.
	ShowcaseConfig map[string]any

	// Title is the editorial page title.
	Title string

	// MetaDescription is the plain-text summary description.
	MetaDescription string

	// ContentMarkdown is the decrypted SYSTEM_ADMIN-authored Markdown source.
	ContentMarkdown string

	// RenderedHTML is the allow-list sanitized HTML produced server-side in Go.
	RenderedHTML string

	// ContentSHA384 is the 96-character lowercase hex SHA-384 integrity digest.
	ContentSHA384 string

	// Status classifies DRAFT vs. permanently immutable PUBLISHED revisions.
	Status PageRevisionStatus

	// ChangeSummary records the decrypted editorial summary for this revision.
	ChangeSummary string

	// ServiceVersion stamps the website-service SemVer that compiled this revision.
	ServiceVersion string

	// ID is the permanent UUIDv7 identifier of the revision.
	ID uuid.UUID

	// PageID references the owning StaticPage UUIDv7.
	PageID uuid.UUID

	// AuthorUserID records the SYSTEM_ADMIN (or BootstrapSystemAuthorID) who authored this revision.
	AuthorUserID uuid.UserID

	// RevisionNumber is the monotonic 1-based revision index per page.
	RevisionNumber int32

	// RequiresOperatorReview flags bootstrap placeholder revisions awaiting review.
	RequiresOperatorReview bool
}

// PageView bundles a [StaticPage] with its active published [PageRevision] and
// HTTP ETag/SHA-384 cache validators.
type PageView struct {
	// Page carries the StaticPage metadata and RBAC allow-list.
	Page StaticPage

	// Revision carries the live PUBLISHED PageRevision.
	Revision PageRevision

	// ETag is the strong quoted HTTP ETag derived from ContentSHA384 and RevisionNumber.
	ETag string

	// ContentSHA384 is the 96-character hex SHA-384 digest of the published payload.
	ContentSHA384 string

	// PublishedAt is the UTC timestamp when this publication became active.
	PublishedAt time.Time

	// PublishedByUserID is the UUIDv7 of the SYSTEM_ADMIN (or bootstrap actor) who published it.
	PublishedByUserID uuid.UserID
}

// PortalWidgetSnapshot represents a sanitized, AEAD-protected buffered
// /portal/* service-result snapshot in website.service_result_snapshots.
type PortalWidgetSnapshot struct {
	// ID is the UUIDv7 identifier of the snapshot row.
	ID uuid.UUID

	// WidgetKey identifies the closed portal widget slot.
	WidgetKey PortalWidgetKey

	// SourceService names the originating microservice.
	SourceService string

	// PayloadJSON holds the sanitized non-PII UTF-8 JSON document.
	PayloadJSON json.RawMessage

	// ContentSHA384 is the 96-character lowercase hex SHA-384 digest of PayloadJSON.
	ContentSHA384 string

	// RequiredRoles lists the RBAC roles permitted to view this widget.
	RequiredRoles []Role

	// RefreshedAt is the UTC timestamp when the snapshot was last refreshed.
	RefreshedAt time.Time

	// ExpiresAt is the UTC freshness expiration timestamp.
	ExpiresAt time.Time

	// IsStale reports whether wall-clock UTC time has reached or passed ExpiresAt.
	IsStale bool

	// ServiceVersion stamps the producing source_service SemVer.
	ServiceVersion string
}

// OutboxEvent represents a single domain event row encrypted in
// website.outbox_events for NATS JetStream relay on stream WEBSITE_EVENTS.
type OutboxEvent struct {
	// ID is the RFC 9562 UUIDv7 outbox row and Nats-Msg-Id deduplication identifier.
	ID uuid.UUID

	// Subject is the NATS JetStream subject (for example, "website.page.published").
	Subject string

	// Payload holds the serialized commonv1.EventEnvelope Protobuf bytes.
	Payload []byte

	// Headers carries optional W3C traceparent and metadata headers.
	Headers map[string]string

	// CreatedAt is the UTC timestamp when the outbox row was enqueued.
	CreatedAt time.Time

	// PublishedAt records when the relay published the message to NATS JetStream.
	PublishedAt *time.Time
}

// Validate verifies that the outbox event carries a non-empty subject and payload.
func (e OutboxEvent) Validate() error {
	if strings.TrimSpace(e.Subject) == "" {
		return fmt.Errorf("%w: outbox event subject must not be empty", ErrInvalidArgument)
	}
	if len(e.Payload) == 0 {
		return fmt.Errorf("%w: outbox event payload must not be empty", ErrInvalidArgument)
	}
	return nil
}

// ExportedRevisionSummary summarizes a page revision authored by a data subject
// for GDPR Art. 15 / Art. 20 federated personal data exports (ADR-0025).
type ExportedRevisionSummary struct {
	// PageID is the UUIDv7 string of the parent page.
	PageID string `json:"page_id"`

	// Slug is the URL slug of the parent page.
	Slug string `json:"slug"`

	// Locale is the BCP-47 locale of the parent page.
	Locale string `json:"locale"`

	// PageType classifies the parent page.
	PageType string `json:"page_type"`

	// RevisionID is the UUIDv7 string of the authored revision.
	RevisionID string `json:"revision_id"`

	// RevisionNumber is the monotonic revision index.
	RevisionNumber int32 `json:"revision_number"`

	// Title is the editorial title authored in this revision.
	Title string `json:"title"`

	// Status is DRAFT or PUBLISHED.
	Status string `json:"status"`

	// CreatedAt is the RFC 3339 UTC timestamp when the revision was created.
	CreatedAt time.Time `json:"created_at"`
}

// ExportedPublicationSummary summarizes a live publication action executed by a
// data subject for GDPR Art. 15 / Art. 20 federated personal data exports.
type ExportedPublicationSummary struct {
	// PageID is the UUIDv7 string of the published page.
	PageID string `json:"page_id"`

	// Slug is the URL slug of the published page.
	Slug string `json:"slug"`

	// Locale is the BCP-47 locale of the published page.
	Locale string `json:"locale"`

	// PublishedRevisionID is the UUIDv7 string of the live published revision.
	PublishedRevisionID string `json:"published_revision_id"`

	// PublishedAt is the RFC 3339 UTC timestamp of publication.
	PublishedAt time.Time `json:"published_at"`
}

// UserDataExportSection carries sanitized non-secret website-service records
// associated with a user UUIDv7 for GDPR Art. 15 / Art. 20 portability.
type UserDataExportSection struct {
	// AuthoredRevisions lists page revisions authored by the user.
	AuthoredRevisions []ExportedRevisionSummary `json:"authored_revisions,omitempty"`

	// Publications lists live page publications enacted by the user.
	Publications []ExportedPublicationSummary `json:"publications,omitempty"`
}
