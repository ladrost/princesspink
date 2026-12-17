// SPDX-License-Identifier: BSD-3-Clause

package repository

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ladrost/princesspink/libs/crypto"
	"github.com/ladrost/princesspink/libs/uuid"
	"github.com/ladrost/princesspink/services/user-admin/internal/domain"
)

const (
	gdprRequestsTableName        = "gdpr_requests"
	gdprRequestsResolutionCol    = "resolution_reason_enc"
	gdprExportFormatJSONV1       = "JSON_V1"
	gdprExportSchemaVersionV1    = "princesspink.gdpr.export.v1"
	defaultAuditSummaryMaxRows   = 500
	defaultSessionExportMaxRows  = 500
	defaultGdprExportMaxRequests = 500
	defaultGdprPageSize          = 25
	maxGdprPageSize              = 100
)

// GdprRequestFilter configures cursor-paginated queries over user_admin.gdpr_requests.
type GdprRequestFilter struct {
	// Now provides the reference UTC timestamp for OverdueOnly comparisons.
	Now time.Time

	// UserID optionally scopes results to a single data subject.
	UserID *uuid.UserID

	// RequestType optionally filters by statutory GdprRequestType.
	RequestType *domain.GdprRequestType

	// Status optionally filters by GdprRequestStatus.
	Status *domain.GdprRequestStatus

	// Cursor returns DSRs strictly older than Cursor (id < cursor) newest first.
	Cursor *uuid.UUID

	// Limit caps page size (defaults to 25, max 100).
	Limit int32

	// OverdueOnly restricts results to open DSRs past COALESCE(extended_due_at, due_at).
	OverdueOnly bool
}

// GdprRequestPage returns one cursor-paginated page of DSR records.
type GdprRequestPage struct {
	// Requests lists matching DSR rows ordered newest first (id DESC).
	Requests []StoredGdprRequest

	// NextCursor identifies the last returned ID when HasMore is true.
	NextCursor *uuid.UUID

	// HasMore reports whether additional matching rows exist beyond NextCursor.
	HasMore bool
}

// GdprRequestStatusCount holds a bounded (request_type, status) count for
// low-cardinality Prometheus SLA metrics (zero user_uuid labels).
type GdprRequestStatusCount struct {
	// Type classifies the DSR.
	Type domain.GdprRequestType

	// Status classifies the DSR workflow state.
	Status domain.GdprRequestStatus

	// Count holds the current number of matching DSR rows.
	Count int64
}

// GdprSLAMetricCounts summarizes platform-wide GDPR DSR counts and overdue SLA
// breaches without any personal or high-cardinality identifiers.
type GdprSLAMetricCounts struct {
	// StatusCounts groups all DSR rows by (request_type, status).
	StatusCounts []GdprRequestStatusCount

	// OverdueCount counts open DSRs past their effective Art. 12(3) deadline.
	OverdueCount int64
}

// GdprSweepCutoffs bundles the UTC cutoff timestamps evaluated by
// [GdprRepository.CountPendingSweepCandidates] during `user-admin gdpr-sweep --dry-run`.
type GdprSweepCutoffs struct {
	// Now is the reference UTC timestamp for due erasures, export TTLs, invitations, and ban holds.
	Now time.Time

	// TokenCutoff is the expiration cutoff for hard-deleting stale auth tokens.
	TokenCutoff time.Time

	// SessionCutoff is the expiration/revocation cutoff for hard-deleting stale sessions.
	SessionCutoff time.Time

	// NoteCutoff is the terminal timestamp cutoff for scrubbing old promotion notes.
	NoteCutoff time.Time
}

// GdprSweepCandidateCounts summarizes pending Art. 5(1)(e) retention and
// Art. 17 erasure work inspected read-only during `--dry-run` (ADR-0025).
type GdprSweepCandidateCounts struct {
	// DueErasures counts GRACE_PERIOD ERASURE DSRs with execute_after <= Now.
	DueErasures int64

	// ExpiredExportArtifacts counts unpurged gdpr_export_artifacts with expires_at <= Now.
	ExpiredExportArtifacts int64

	// ExpiredTokens counts email_verification, password_reset, and email_change tokens <= TokenCutoff.
	ExpiredTokens int64

	// ExpiredSessions counts expired or revoked sessions <= SessionCutoff.
	ExpiredSessions int64

	// StaleInvitations counts PENDING group_invitations with expires_at <= Now.
	StaleInvitations int64

	// ExpiredPromotionNotes counts terminal gm_promotion_requests retaining notes <= NoteCutoff.
	ExpiredPromotionNotes int64

	// ExpiredBanHolds counts user_bans rows with retention_expires_at <= Now.
	ExpiredBanHolds int64
}

// StoredGdprRequest represents a persisted row in user_admin.gdpr_requests
// before per-user PII decryption of UserStatementEnc (ADR-0024, ADR-0025).
type StoredGdprRequest struct {
	// ID is the RFC 9562 UUIDv7 primary key of the DSR.
	ID uuid.UUID

	// UserID is the data subject's UUIDv7.
	UserID uuid.UserID

	// Type classifies the statutory GDPR right invoked.
	Type domain.GdprRequestType

	// Status tracks the DSR workflow state.
	Status domain.GdprRequestStatus

	// GroundsCode records a bounded non-PII statutory ground code when applicable.
	GroundsCode string

	// UserStatementEnc holds the ppenc1 AEAD ciphertext sealed under user_pii_dek (nil when absent or scrubbed).
	UserStatementEnc []byte

	// ResolutionReason is the decrypted non-PII controller rationale sealed under the schema DEK.
	ResolutionReason string

	// LegalHoldBasis records any Art. 17(3) statutory exception applied.
	LegalHoldBasis *domain.LegalHoldBasis

	// RequestedByActorID identifies the initiating user or admin actor.
	RequestedByActorID uuid.UserID

	// ResolvedByAdminID identifies the MFA-verified SYSTEM_ADMIN who resolved the DSR, if any.
	ResolvedByAdminID *uuid.UserID

	// RequestedAt is the UTC timestamp when the DSR was opened.
	RequestedAt time.Time

	// DueAt is the statutory Art. 12(3) response deadline (default +30 days).
	DueAt time.Time

	// ExtendedDueAt records any Art. 12(3) extension (capped at requested_at + 90 days).
	ExtendedDueAt *time.Time

	// ExecuteAfter schedules irreversible erasure execution after the grace period.
	ExecuteAfter *time.Time

	// CompletedAt records when the DSR reached a terminal state.
	CompletedAt *time.Time

	// UpdatedAt is the UTC last modification timestamp.
	UpdatedAt time.Time

	// RecipientAcknowledgments lists Art. 19 downstream microservice fulfillment records.
	RecipientAcknowledgments []domain.GdprRecipientAcknowledgment
}

// StoredGdprExportArtifact represents a persisted row in
// user_admin.gdpr_export_artifacts including the per-user encrypted PayloadEnc
// (ADR-0024, ADR-0025).
type StoredGdprExportArtifact struct {
	// ID is the RFC 9562 UUIDv7 primary key of the artifact.
	ID uuid.UUID

	// RequestID links 1:1 to user_admin.gdpr_requests(id).
	RequestID uuid.UUID

	// UserID references user_admin.users(id).
	UserID uuid.UserID

	// ExportFormat identifies the portable encoding format ("JSON_V1").
	ExportFormat string

	// ExportSchemaVersion identifies the export schema version ("princesspink.gdpr.export.v1").
	ExportSchemaVersion string

	// IncludedContexts lists the bounded contexts bundled in the export.
	IncludedContexts []string

	// PayloadEnc holds the ppenc1 AEAD ciphertext sealed via per-user user_pii_dek (nil once purged).
	PayloadEnc []byte

	// PayloadSHA384 records the hex-encoded SHA-384 integrity digest of the plaintext JSON bundle.
	PayloadSHA384 string

	// PayloadSizeBytes records the plaintext JSON bundle byte size.
	PayloadSizeBytes int64

	// GeneratedAt is the UTC timestamp when the export was assembled.
	GeneratedAt time.Time

	// ExpiresAt is the UTC deadline after which payload_enc must be purged (+72h).
	ExpiresAt time.Time

	// DownloadedAt records the most recent UTC download timestamp, if downloaded.
	DownloadedAt *time.Time

	// PurgedAt records when payload_enc was wiped to NULL, if purged.
	PurgedAt *time.Time
}

// ToDomain converts a [StoredGdprExportArtifact] into its metadata-only
// [domain.GdprExportArtifact] projection without exposing ciphertext bytes.
func (a StoredGdprExportArtifact) ToDomain() domain.GdprExportArtifact {
	contexts := append([]string(nil), a.IncludedContexts...)
	return domain.GdprExportArtifact{
		ID:                  a.ID,
		RequestID:           a.RequestID,
		UserID:              a.UserID,
		ExportFormat:        a.ExportFormat,
		ExportSchemaVersion: a.ExportSchemaVersion,
		IncludedContexts:    contexts,
		PayloadSHA384:       a.PayloadSHA384,
		PayloadSizeBytes:    a.PayloadSizeBytes,
		GeneratedAt:         a.GeneratedAt.UTC(),
		ExpiresAt:           a.ExpiresAt.UTC(),
		DownloadedAt:        utcTimePtr(a.DownloadedAt),
		PurgedAt:            utcTimePtr(a.PurgedAt),
	}
}

// ExportMFAFactor carries strictly non-secret MFA enrollment metadata for
// inclusion in GDPR Art. 15/20 exports (ADR-0025 §3.3).
type ExportMFAFactor struct {
	// ID is the MFA credential UUIDv7.
	ID uuid.UUID

	// Method identifies TOTP or WEBAUTHN.
	Method domain.MFAMethod

	// VerifiedAt records when the factor was confirmed.
	VerifiedAt *time.Time

	// CreatedAt records when the factor was enrolled.
	CreatedAt time.Time
}

// ExportSessionRecord carries own session metadata (never refresh token or
// User-Agent hashes) for GDPR Art. 15/20 exports (ADR-0025 §3.3).
type ExportSessionRecord struct {
	// ID is the session UUIDv7.
	ID uuid.UUID

	// Scope is the session authorization scope.
	Scope domain.SessionScope

	// IPPrefixEnc holds the optional per-user PII DEK ciphertext of the anonymized IP prefix.
	IPPrefixEnc []byte

	// MFAVerifiedAt records the latest MFA verification timestamp on the session.
	MFAVerifiedAt *time.Time

	// LastPresenceAt records the latest Eco Modus presence heartbeat.
	LastPresenceAt time.Time

	// ExpiresAt is the session expiration timestamp.
	ExpiresAt time.Time

	// RevokedAt records when the session was revoked or rotated, if applicable.
	RevokedAt *time.Time

	// RevokedReason records the non-PII revocation reason code, if revoked.
	RevokedReason string

	// CreatedAt is the UTC creation timestamp.
	CreatedAt time.Time
}

// ExportGroupMembership carries strictly the data subject's own Group
// membership metadata and campaign Group name without exposing other members'
// PII (GDPR Art. 15(4), Art. 20(4)).
type ExportGroupMembership struct {
	// MembershipID is the group_memberships UUIDv7.
	MembershipID uuid.UUID

	// GroupID is the campaign Group UUIDv7.
	GroupID uuid.GroupID

	// GroupName is the decrypted Group campaign name.
	GroupName string

	// GroupStatus is the Group lifecycle state (LOBBY, ACTIVE, PAUSED_NO_GM, ARCHIVED).
	GroupStatus domain.GroupStatus

	// MemberRole is PLAYER or GAME_MASTER.
	MemberRole domain.GroupMemberRole

	// SelectedCharacterID is the logical UUIDv7 of the owned Character played in the Group, if any.
	SelectedCharacterID *uuid.CharacterID

	// SelectionLockedAt records when character selection locked upon Group start.
	SelectionLockedAt *time.Time

	// JoinedAt is the UTC timestamp when the user joined the Group.
	JoinedAt time.Time

	// RemovedAt records when the membership ended, if removed.
	RemovedAt *time.Time
}

// ExportGmPromotion carries the data subject's own peer GM promotion view with
// third-party user IDs and third-party notes strictly redacted (GDPR Art. 15(4)).
type ExportGmPromotion struct {
	// RequestID is the promotion request UUIDv7.
	RequestID uuid.UUID

	// Direction is "OUTGOING" when initiated by the data subject or "INCOMING_REVIEWED" when reviewed as GM.
	Direction string

	// Status is the promotion workflow state.
	Status domain.GmPromotionStatus

	// RequestNoteEnc holds the requester's own per-user encrypted note (nil for INCOMING_REVIEWED).
	RequestNoteEnc []byte

	// DecisionReason holds the GM's own decrypted review note (empty for OUTGOING so third-party notes never leak).
	DecisionReason string

	// DecidedAt records when the request reached a terminal state.
	DecidedAt *time.Time

	// ExpiresAt is the review expiration timestamp.
	ExpiresAt time.Time

	// CreatedAt is the creation timestamp.
	CreatedAt time.Time
}

// ExportAuditRecord carries user-scoped strictly zero-PII audit metadata for
// GDPR Art. 15/20 exports without exposing third-party actor identifiers.
type ExportAuditRecord struct {
	// ID is the audit_logs UUIDv7.
	ID uuid.UUID

	// OccurredAt is the UTC event timestamp.
	OccurredAt time.Time

	// Action is the canonical uppercase action code.
	Action string

	// TargetType identifies the mutated entity category.
	TargetType string

	// TargetID optionally identifies the non-PII target UUIDv7.
	TargetID *uuid.UUID

	// GroupID optionally identifies the Group UUIDv7 context.
	GroupID *uuid.GroupID

	// ServiceVersion is the producing user-admin SemVer string.
	ServiceVersion string

	// OldState holds the decrypted zero-PII pre-mutation snapshot.
	OldState map[string]any

	// NewState holds the decrypted zero-PII post-mutation snapshot.
	NewState map[string]any

	// Metadata holds the decrypted zero-PII operational metadata.
	Metadata map[string]any
}

// UserAdminExportSnapshot aggregates all sanitized personal data rows across
// user_admin.* required to assemble a deterministic Art. 15/20 JSON export.
type UserAdminExportSnapshot struct {
	// MFAFactors lists non-secret MFA enrollment metadata.
	MFAFactors []ExportMFAFactor

	// RecoveryCodesRemainingCount counts unused single-use recovery codes (never exposing hashes).
	RecoveryCodesRemainingCount int

	// Sessions lists the data subject's session records.
	Sessions []ExportSessionRecord

	// GdprRequests lists the data subject's DSR history.
	GdprRequests []StoredGdprRequest

	// GroupMemberships lists the data subject's own Group memberships.
	GroupMemberships []ExportGroupMembership

	// GmPromotions lists the data subject's promotion history with third-party PII redacted.
	GmPromotions []ExportGmPromotion

	// UserBans lists the data subject's ban summaries without third-party admin IDs.
	UserBans []domain.UserBan

	// AuditLogs lists user-scoped zero-PII audit events.
	AuditLogs []ExportAuditRecord
}

type sweepConn interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
	Release()
}

// GdprRepository persists and queries GDPR Data-Subject Requests, encrypted
// Art. 15/20 export artifacts, Art. 19 recipient acknowledgments, and sanitized
// export snapshots in PostgreSQL 19+ (ADR-0024, ADR-0025).
type GdprRepository struct {
	pool        DBTX
	acquireConn func(ctx context.Context) (sweepConn, error)
	keyRing     *crypto.KeyRing
	audits      *AuditRecorder
}

// NewGdprRepository constructs a [GdprRepository] backed by pool and
// user-admin's schema [crypto.KeyRing].
func NewGdprRepository(pool *pgxpool.Pool, keyRing *crypto.KeyRing) (*GdprRepository, error) {
	if pool == nil {
		return nil, fmt.Errorf("%w: postgres pool is nil", domain.ErrInvalidArgument)
	}
	return newGdprRepository(pool, func(ctx context.Context) (sweepConn, error) {
		return pool.Acquire(ctx)
	}, keyRing)
}

func newGdprRepository(
	db DBTX,
	acquireConn func(ctx context.Context) (sweepConn, error),
	keyRing *crypto.KeyRing,
) (*GdprRepository, error) {
	if db == nil {
		return nil, fmt.Errorf("%w: postgres pool is nil", domain.ErrInvalidArgument)
	}
	if keyRing == nil {
		return nil, fmt.Errorf("%w: key ring is nil", domain.ErrInvalidArgument)
	}
	audits, err := NewAuditRecorder(keyRing, "0.1.0")
	if err != nil {
		return nil, fmt.Errorf("create audit opener for gdpr repository: %w", err)
	}
	return &GdprRepository{
		pool:        db,
		acquireConn: acquireConn,
		keyRing:     keyRing,
		audits:      audits,
	}, nil
}

// HasOpenGdprRequest reports whether userID currently has an active (PENDING,
// IN_PROGRESS, or GRACE_PERIOD) DSR of type reqType.
func (r *GdprRepository) HasOpenGdprRequest(
	ctx context.Context,
	db DBTX,
	userID uuid.UserID,
	reqType domain.GdprRequestType,
) (bool, error) {
	if db == nil {
		db = r.pool
	}
	if userID.IsNil() || !reqType.IsValid() {
		return false, fmt.Errorf("%w: user_id and request_type are required", domain.ErrInvalidArgument)
	}
	const existsSQL = `
		SELECT EXISTS (
			SELECT 1
			FROM user_admin.gdpr_requests
			WHERE user_id = $1
			  AND request_type = $2
			  AND status IN ('PENDING', 'IN_PROGRESS', 'GRACE_PERIOD')
		)
	`
	var exists bool
	if err := db.QueryRow(ctx, existsSQL, userID.String(), string(reqType)).Scan(&exists); err != nil {
		return false, fmt.Errorf("check open gdpr_requests: %w", MapPGError(err))
	}
	return exists, nil
}

// GetLatestExportArtifactForUser fetches the most recently generated
// user_admin.gdpr_export_artifacts row for userID (used to enforce
// GDPR_EXPORT_COOLDOWN). Returns [domain.ErrNotFound] when none exists.
func (r *GdprRepository) GetLatestExportArtifactForUser(
	ctx context.Context,
	db DBTX,
	userID uuid.UserID,
) (StoredGdprExportArtifact, error) {
	if db == nil {
		db = r.pool
	}
	if userID.IsNil() {
		return StoredGdprExportArtifact{}, fmt.Errorf("%w: user_id must not be nil", domain.ErrInvalidArgument)
	}
	const querySQL = `
		SELECT
			id, request_id, user_id, export_format, export_schema_version,
			included_contexts_json, payload_enc, payload_sha384, payload_size_bytes,
			generated_at, expires_at, downloaded_at, purged_at
		FROM user_admin.gdpr_export_artifacts
		WHERE user_id = $1
		ORDER BY generated_at DESC, id DESC
		LIMIT 1
	`
	return scanStoredExportArtifact(db.QueryRow(ctx, querySQL, userID.String()))
}

// CreateAccessExportRequestAndArtifact persists a completed ACCESS_EXPORT DSR
// and its per-user encrypted artifact atomically inside db.
func (r *GdprRepository) CreateAccessExportRequestAndArtifact(
	ctx context.Context,
	db DBTX,
	req StoredGdprRequest,
	artifact StoredGdprExportArtifact,
) (StoredGdprRequest, StoredGdprExportArtifact, error) {
	if db == nil {
		db = r.pool
	}
	if req.ID.IsNil() || req.UserID.IsNil() || req.RequestedByActorID.IsNil() ||
		!req.Type.IsValid() || !req.Status.IsValid() ||
		artifact.ID.IsNil() || artifact.RequestID != req.ID || artifact.UserID != req.UserID ||
		len(artifact.PayloadEnc) == 0 || artifact.PayloadSHA384 == "" {
		return StoredGdprRequest{}, StoredGdprExportArtifact{}, fmt.Errorf("%w: invalid access export persistence parameters", domain.ErrInvalidArgument)
	}

	persistedReq, err := r.CreateGdprRequest(ctx, db, req)
	if err != nil {
		return StoredGdprRequest{}, StoredGdprExportArtifact{}, err
	}
	requestedAt := persistedReq.RequestedAt

	contexts := artifact.IncludedContexts
	if len(contexts) == 0 {
		contexts = []string{"user_admin"}
	}
	contextsJSON, err := json.Marshal(contexts)
	if err != nil {
		return StoredGdprRequest{}, StoredGdprExportArtifact{}, fmt.Errorf("marshal included_contexts_json: %w", err)
	}
	generatedAt := artifact.GeneratedAt.UTC()
	if generatedAt.IsZero() {
		generatedAt = requestedAt
	}
	expiresAt := artifact.ExpiresAt.UTC()
	if expiresAt.IsZero() {
		expiresAt = generatedAt.Add(72 * time.Hour)
	}
	exportFormat := artifact.ExportFormat
	if exportFormat == "" {
		exportFormat = gdprExportFormatJSONV1
	}
	schemaVer := artifact.ExportSchemaVersion
	if schemaVer == "" {
		schemaVer = gdprExportSchemaVersionV1
	}

	const insertArtSQL = `
		INSERT INTO user_admin.gdpr_export_artifacts (
			id,
			request_id,
			user_id,
			export_format,
			export_schema_version,
			included_contexts_json,
			payload_enc,
			payload_sha384,
			payload_size_bytes,
			generated_at,
			expires_at,
			downloaded_at,
			purged_at
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)
	`
	if _, err := db.Exec(
		ctx,
		insertArtSQL,
		artifact.ID.String(),
		artifact.RequestID.String(),
		artifact.UserID.String(),
		exportFormat,
		schemaVer,
		contextsJSON,
		artifact.PayloadEnc,
		artifact.PayloadSHA384,
		artifact.PayloadSizeBytes,
		generatedAt,
		expiresAt,
		artifact.DownloadedAt,
		artifact.PurgedAt,
	); err != nil {
		return StoredGdprRequest{}, StoredGdprExportArtifact{}, fmt.Errorf("insert user_admin.gdpr_export_artifacts: %w", MapPGError(err))
	}

	artifact.ExportFormat = exportFormat
	artifact.ExportSchemaVersion = schemaVer
	artifact.IncludedContexts = append([]string(nil), contexts...)
	artifact.GeneratedAt = generatedAt
	artifact.ExpiresAt = expiresAt
	return persistedReq, artifact, nil
}

// GetGdprRequestByID fetches a single DSR row and its Art. 19 downstream
// recipient acknowledgments by UUIDv7 identifier.
func (r *GdprRepository) GetGdprRequestByID(ctx context.Context, db DBTX, requestID uuid.UUID) (StoredGdprRequest, error) {
	if db == nil {
		db = r.pool
	}
	if requestID.IsNil() {
		return StoredGdprRequest{}, fmt.Errorf("%w: request_id must not be nil", domain.ErrInvalidArgument)
	}
	const querySQL = `
		SELECT
			id, user_id, request_type, status, grounds_code,
			user_statement_enc, resolution_reason_enc, legal_hold_basis,
			requested_by_actor_id, resolved_by_admin_id,
			requested_at, due_at, extended_due_at, execute_after,
			completed_at, updated_at
		FROM user_admin.gdpr_requests
		WHERE id = $1
	`
	rec, err := r.scanStoredGdprRequest(ctx, db.QueryRow(ctx, querySQL, requestID.String()))
	if err != nil {
		return StoredGdprRequest{}, err
	}
	acks, err := r.listRecipientAcksByRequestID(ctx, db, requestID)
	if err != nil {
		return StoredGdprRequest{}, err
	}
	rec.RecipientAcknowledgments = acks
	return rec, nil
}

// CreateGdprRequest inserts a tracked DSR into user_admin.gdpr_requests.
// Partial unique index idx_gdpr_requests_one_open_per_type maps concurrent
// duplicate open DSRs of the same type cleanly to [domain.ErrConflict].
func (r *GdprRepository) CreateGdprRequest(ctx context.Context, db DBTX, req StoredGdprRequest) (StoredGdprRequest, error) {
	if db == nil {
		db = r.pool
	}
	if req.ID.IsNil() || req.UserID.IsNil() || req.RequestedByActorID.IsNil() || !req.Type.IsValid() || !req.Status.IsValid() {
		return StoredGdprRequest{}, fmt.Errorf("%w: invalid gdpr_requests record", domain.ErrInvalidArgument)
	}
	requestedAt := req.RequestedAt.UTC()
	if requestedAt.IsZero() {
		requestedAt = time.Now().UTC()
	}
	dueAt := req.DueAt.UTC()
	if dueAt.IsZero() {
		dueAt = requestedAt.Add(30 * 24 * time.Hour)
	}
	updatedAt := req.UpdatedAt.UTC()
	if updatedAt.IsZero() {
		updatedAt = requestedAt
	}

	args, err := r.prepareGdprRequestWriteArgs(ctx, req)
	if err != nil {
		return StoredGdprRequest{}, err
	}

	const insertSQL = `
		INSERT INTO user_admin.gdpr_requests (
			id,
			user_id,
			request_type,
			status,
			grounds_code,
			user_statement_enc,
			resolution_reason_enc,
			legal_hold_basis,
			requested_by_actor_id,
			resolved_by_admin_id,
			requested_at,
			due_at,
			extended_due_at,
			execute_after,
			completed_at,
			updated_at
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16)
	`
	if _, err := db.Exec(
		ctx,
		insertSQL,
		req.ID.String(),
		req.UserID.String(),
		req.Type.String(),
		req.Status.String(),
		args.grounds,
		req.UserStatementEnc,
		args.resolutionEnc,
		args.legalHold,
		req.RequestedByActorID.String(),
		args.resolvedByAdmin,
		requestedAt,
		dueAt,
		utcTimePtr(req.ExtendedDueAt),
		utcTimePtr(req.ExecuteAfter),
		utcTimePtr(req.CompletedAt),
		updatedAt,
	); err != nil {
		return StoredGdprRequest{}, fmt.Errorf("insert user_admin.gdpr_requests: %w", MapPGError(err))
	}

	req.RequestedAt = requestedAt
	req.DueAt = dueAt
	req.UpdatedAt = updatedAt
	req.ExtendedDueAt = utcTimePtr(req.ExtendedDueAt)
	req.ExecuteAfter = utcTimePtr(req.ExecuteAfter)
	req.CompletedAt = utcTimePtr(req.CompletedAt)
	return req, nil
}

// GetGdprRequestByIDForUpdate locks and fetches a single DSR row and its
// Art. 19 downstream recipient acknowledgments inside db.
func (r *GdprRepository) GetGdprRequestByIDForUpdate(ctx context.Context, db DBTX, requestID uuid.UUID) (StoredGdprRequest, error) {
	if db == nil {
		db = r.pool
	}
	if requestID.IsNil() {
		return StoredGdprRequest{}, fmt.Errorf("%w: request_id must not be nil", domain.ErrInvalidArgument)
	}
	const querySQL = `
		SELECT
			id, user_id, request_type, status, grounds_code,
			user_statement_enc, resolution_reason_enc, legal_hold_basis,
			requested_by_actor_id, resolved_by_admin_id,
			requested_at, due_at, extended_due_at, execute_after,
			completed_at, updated_at
		FROM user_admin.gdpr_requests
		WHERE id = $1
		FOR UPDATE
	`
	rec, err := r.scanStoredGdprRequest(ctx, db.QueryRow(ctx, querySQL, requestID.String()))
	if err != nil {
		return StoredGdprRequest{}, err
	}
	acks, err := r.listRecipientAcksByRequestID(ctx, db, requestID)
	if err != nil {
		return StoredGdprRequest{}, err
	}
	rec.RecipientAcknowledgments = acks
	return rec, nil
}

// GetOpenGdprRequestByUserAndTypeForUpdate locks and returns the currently open
// DSR (PENDING, IN_PROGRESS, or GRACE_PERIOD) for (userID, reqType), if any.
func (r *GdprRepository) GetOpenGdprRequestByUserAndTypeForUpdate(
	ctx context.Context,
	db DBTX,
	userID uuid.UserID,
	reqType domain.GdprRequestType,
) (StoredGdprRequest, error) {
	if db == nil {
		db = r.pool
	}
	if userID.IsNil() || !reqType.IsValid() {
		return StoredGdprRequest{}, fmt.Errorf("%w: valid user_id and request_type are required", domain.ErrInvalidArgument)
	}
	const querySQL = `
		SELECT
			id, user_id, request_type, status, grounds_code,
			user_statement_enc, resolution_reason_enc, legal_hold_basis,
			requested_by_actor_id, resolved_by_admin_id,
			requested_at, due_at, extended_due_at, execute_after,
			completed_at, updated_at
		FROM user_admin.gdpr_requests
		WHERE user_id = $1
		  AND request_type = $2
		  AND status IN ('PENDING', 'IN_PROGRESS', 'GRACE_PERIOD')
		ORDER BY requested_at DESC, id DESC
		LIMIT 1
		FOR UPDATE
	`
	rec, err := r.scanStoredGdprRequest(ctx, db.QueryRow(ctx, querySQL, userID.String(), reqType.String()))
	if err != nil {
		return StoredGdprRequest{}, err
	}
	acks, err := r.listRecipientAcksByRequestID(ctx, db, rec.ID)
	if err != nil {
		return StoredGdprRequest{}, err
	}
	rec.RecipientAcknowledgments = acks
	return rec, nil
}

// UpdateGdprRequest persists status, deadline, resolution rationale, and
// legal-hold transitions on an existing user_admin.gdpr_requests row.
func (r *GdprRepository) UpdateGdprRequest(ctx context.Context, db DBTX, req StoredGdprRequest) (StoredGdprRequest, error) {
	if db == nil {
		db = r.pool
	}
	if req.ID.IsNil() || !req.Status.IsValid() {
		return StoredGdprRequest{}, fmt.Errorf("%w: invalid gdpr_requests update", domain.ErrInvalidArgument)
	}
	updatedAt := req.UpdatedAt.UTC()
	if updatedAt.IsZero() {
		updatedAt = time.Now().UTC()
	}

	args, err := r.prepareGdprRequestWriteArgs(ctx, req)
	if err != nil {
		return StoredGdprRequest{}, err
	}

	const updateSQL = `
		UPDATE user_admin.gdpr_requests
		SET status = $2,
		    grounds_code = $3,
		    resolution_reason_enc = $4,
		    legal_hold_basis = $5,
		    resolved_by_admin_id = $6,
		    extended_due_at = $7,
		    execute_after = $8,
		    completed_at = $9,
		    updated_at = $10
		WHERE id = $1
		RETURNING
			id, user_id, request_type, status, grounds_code,
			user_statement_enc, resolution_reason_enc, legal_hold_basis,
			requested_by_actor_id, resolved_by_admin_id,
			requested_at, due_at, extended_due_at, execute_after,
			completed_at, updated_at
	`
	updated, err := r.scanStoredGdprRequest(ctx, db.QueryRow(
		ctx,
		updateSQL,
		req.ID.String(),
		req.Status.String(),
		args.grounds,
		args.resolutionEnc,
		args.legalHold,
		args.resolvedByAdmin,
		utcTimePtr(req.ExtendedDueAt),
		utcTimePtr(req.ExecuteAfter),
		utcTimePtr(req.CompletedAt),
		updatedAt,
	))
	if err != nil {
		return StoredGdprRequest{}, err
	}
	acks, err := r.listRecipientAcksByRequestID(ctx, db, updated.ID)
	if err != nil {
		return StoredGdprRequest{}, err
	}
	updated.RecipientAcknowledgments = acks
	return updated, nil
}

type gdprRequestWriteArgs struct {
	grounds         *string
	legalHold       *string
	resolvedByAdmin *string
	resolutionEnc   []byte
}

func (r *GdprRepository) prepareGdprRequestWriteArgs(ctx context.Context, req StoredGdprRequest) (gdprRequestWriteArgs, error) {
	var out gdprRequestWriteArgs
	if req.ResolutionReason != "" {
		enc, err := r.sealColumnText(ctx, gdprRequestsTableName, gdprRequestsResolutionCol, req.ID.String(), req.ResolutionReason)
		if err != nil {
			return gdprRequestWriteArgs{}, err
		}
		out.resolutionEnc = enc
	}
	if req.GroundsCode != "" {
		out.grounds = &req.GroundsCode
	}
	if req.LegalHoldBasis != nil && req.LegalHoldBasis.IsValid() {
		s := req.LegalHoldBasis.String()
		out.legalHold = &s
	}
	if req.ResolvedByAdminID != nil && !req.ResolvedByAdminID.IsNil() {
		s := req.ResolvedByAdminID.String()
		out.resolvedByAdmin = &s
	}
	return out, nil
}

// ListGdprRequests executes a cursor-paginated query over user_admin.gdpr_requests
// ordered newest first (id DESC) with optional user, type, status, and overdue filters.
func (r *GdprRepository) ListGdprRequests(ctx context.Context, db DBTX, filter GdprRequestFilter) (GdprRequestPage, error) {
	if db == nil {
		db = r.pool
	}
	limit := filter.Limit
	if limit <= 0 {
		limit = defaultGdprPageSize
	}
	if limit > maxGdprPageSize {
		limit = maxGdprPageSize
	}

	var (
		userArg   *string
		typeArg   *string
		statusArg *string
		cursorArg *string
		nowArg    time.Time
	)
	if filter.UserID != nil {
		if filter.UserID.IsNil() {
			return GdprRequestPage{}, fmt.Errorf("%w: user_id filter must not be nil", domain.ErrInvalidArgument)
		}
		s := filter.UserID.String()
		userArg = &s
	}
	if filter.RequestType != nil {
		if !filter.RequestType.IsValid() {
			return GdprRequestPage{}, fmt.Errorf("%w: invalid request_type filter", domain.ErrInvalidArgument)
		}
		s := filter.RequestType.String()
		typeArg = &s
	}
	if filter.Status != nil {
		if !filter.Status.IsValid() {
			return GdprRequestPage{}, fmt.Errorf("%w: invalid status filter", domain.ErrInvalidArgument)
		}
		s := filter.Status.String()
		statusArg = &s
	}
	if filter.Cursor != nil {
		if filter.Cursor.IsNil() {
			return GdprRequestPage{}, fmt.Errorf("%w: cursor must not be nil", domain.ErrInvalidArgument)
		}
		s := filter.Cursor.String()
		cursorArg = &s
	}
	nowArg = filter.Now.UTC()
	if nowArg.IsZero() {
		nowArg = time.Now().UTC()
	}

	const listSQL = `
		SELECT
			id, user_id, request_type, status, grounds_code,
			user_statement_enc, resolution_reason_enc, legal_hold_basis,
			requested_by_actor_id, resolved_by_admin_id,
			requested_at, due_at, extended_due_at, execute_after,
			completed_at, updated_at
		FROM user_admin.gdpr_requests
		WHERE ($1::uuid IS NULL OR user_id = $1)
		  AND ($2::text IS NULL OR request_type = $2)
		  AND ($3::text IS NULL OR status = $3)
		  AND (
			NOT $4::boolean
			OR (status IN ('PENDING', 'IN_PROGRESS', 'GRACE_PERIOD') AND COALESCE(extended_due_at, due_at) < $5)
		  )
		  AND ($6::uuid IS NULL OR id < $6)
		ORDER BY id DESC
		LIMIT $7
	`
	rows, err := db.Query(ctx, listSQL, userArg, typeArg, statusArg, filter.OverdueOnly, nowArg, cursorArg, limit+1)
	if err != nil {
		return GdprRequestPage{}, fmt.Errorf("list user_admin.gdpr_requests: %w", MapPGError(err))
	}

	items := make([]StoredGdprRequest, 0, limit)
	for rows.Next() {
		rec, scanErr := r.scanStoredGdprRequest(ctx, rows)
		if scanErr != nil {
			rows.Close()
			return GdprRequestPage{}, scanErr
		}
		items = append(items, rec)
	}
	if iterErr := rows.Err(); iterErr != nil {
		rows.Close()
		return GdprRequestPage{}, fmt.Errorf("iterate user_admin.gdpr_requests: %w", iterErr)
	}
	rows.Close()

	var (
		hasMore    bool
		nextCursor *uuid.UUID
	)
	if len(items) > int(limit) {
		hasMore = true
		items = items[:limit]
	}
	if hasMore && len(items) > 0 {
		lastID := items[len(items)-1].ID
		nextCursor = &lastID
	}

	for i := range items {
		acks, ackErr := r.listRecipientAcksByRequestID(ctx, db, items[i].ID)
		if ackErr != nil {
			return GdprRequestPage{}, ackErr
		}
		items[i].RecipientAcknowledgments = acks
	}

	return GdprRequestPage{
		Requests:   items,
		NextCursor: nextCursor,
		HasMore:    hasMore,
	}, nil
}

// SeedRecipientAcknowledgments inserts initial PENDING Art. 19 recipient rows
// for requestID idempotently and returns the full ordered list.
func (r *GdprRepository) SeedRecipientAcknowledgments(
	ctx context.Context,
	db DBTX,
	requestID uuid.UUID,
	services []string,
	now time.Time,
) ([]domain.GdprRecipientAcknowledgment, error) {
	if db == nil {
		db = r.pool
	}
	if requestID.IsNil() {
		return nil, fmt.Errorf("%w: request_id must not be nil", domain.ErrInvalidArgument)
	}
	ts := now.UTC()
	if ts.IsZero() {
		ts = time.Now().UTC()
	}
	const insertSQL = `
		INSERT INTO user_admin.gdpr_recipient_acknowledgments (
			request_id, recipient_service, status, updated_at
		) VALUES ($1, $2, 'PENDING', $3)
		ON CONFLICT (request_id, recipient_service) DO NOTHING
	`
	for _, svc := range services {
		if _, err := db.Exec(ctx, insertSQL, requestID.String(), svc, ts); err != nil {
			return nil, fmt.Errorf("seed gdpr_recipient_acknowledgments (%s): %w", svc, MapPGError(err))
		}
	}
	return r.listRecipientAcksByRequestID(ctx, db, requestID)
}

// UpsertRecipientAcknowledgment persists a downstream microservice Art. 19
// acknowledgment (ACKNOWLEDGED or FAILED) for requestID.
func (r *GdprRepository) UpsertRecipientAcknowledgment(
	ctx context.Context,
	db DBTX,
	ack domain.GdprRecipientAcknowledgment,
) (domain.GdprRecipientAcknowledgment, error) {
	if db == nil {
		db = r.pool
	}
	if ack.RequestID.IsNil() || ack.RecipientService == "" || !ack.Status.IsValid() {
		return domain.GdprRecipientAcknowledgment{}, fmt.Errorf("%w: invalid recipient acknowledgment", domain.ErrInvalidArgument)
	}
	updatedAt := ack.UpdatedAt.UTC()
	if updatedAt.IsZero() {
		updatedAt = time.Now().UTC()
	}
	var svcVerArg *string
	if ack.ServiceVersion != "" {
		svcVerArg = &ack.ServiceVersion
	}

	const upsertSQL = `
		INSERT INTO user_admin.gdpr_recipient_acknowledgments (
			request_id, recipient_service, status, service_version, acknowledged_at, updated_at
		) VALUES ($1, $2, $3, $4, $5, $6)
		ON CONFLICT (request_id, recipient_service) DO UPDATE
		SET status = EXCLUDED.status,
		    service_version = EXCLUDED.service_version,
		    acknowledged_at = EXCLUDED.acknowledged_at,
		    updated_at = EXCLUDED.updated_at
		RETURNING request_id, recipient_service, status, service_version, acknowledged_at, updated_at
	`
	var (
		rawReqID   string
		rawService string
		rawStatus  string
		svcVer     *string
		ackAt      *time.Time
		persisted  time.Time
	)
	if err := db.QueryRow(
		ctx,
		upsertSQL,
		ack.RequestID.String(),
		ack.RecipientService,
		ack.Status.String(),
		svcVerArg,
		utcTimePtr(ack.AcknowledgedAt),
		updatedAt,
	).Scan(&rawReqID, &rawService, &rawStatus, &svcVer, &ackAt, &persisted); err != nil {
		return domain.GdprRecipientAcknowledgment{}, fmt.Errorf("upsert gdpr_recipient_acknowledgments: %w", MapPGError(err))
	}
	parsedReqID, err := uuid.ParseNonNil(rawReqID)
	if err != nil {
		return domain.GdprRecipientAcknowledgment{}, fmt.Errorf("parse ack request_id: %w", err)
	}
	ver := ""
	if svcVer != nil {
		ver = *svcVer
	}
	return domain.GdprRecipientAcknowledgment{
		RequestID:        parsedReqID,
		RecipientService: rawService,
		Status:           domain.GdprRecipientAckStatus(rawStatus),
		ServiceVersion:   ver,
		AcknowledgedAt:   utcTimePtr(ackAt),
		UpdatedAt:        persisted.UTC(),
	}, nil
}

// PurgeUserExportArtifactsForErasure wipes payload_enc to NULL and stamps
// purged_at on all unpurged export bundles owned by userID during Art. 17 erasure.
func (r *GdprRepository) PurgeUserExportArtifactsForErasure(ctx context.Context, db DBTX, userID uuid.UserID, purgedAt time.Time) (int64, error) {
	if db == nil {
		db = r.pool
	}
	if userID.IsNil() {
		return 0, fmt.Errorf("%w: user_id must not be nil", domain.ErrInvalidArgument)
	}
	const purgeSQL = `
		UPDATE user_admin.gdpr_export_artifacts
		SET payload_enc = NULL,
		    payload_sha384 = NULL,
		    payload_size_bytes = NULL,
		    purged_at = $2
		WHERE user_id = $1
		  AND purged_at IS NULL
	`
	tag, err := db.Exec(ctx, purgeSQL, userID.String(), purgedAt.UTC())
	if err != nil {
		return 0, fmt.Errorf("purge user gdpr_export_artifacts for erasure: %w", MapPGError(err))
	}
	return tag.RowsAffected(), nil
}

// ScrubUserGdprRequestsForErasure clears user_statement_enc across all DSR rows
// belonging to userID and closes any other open non-erasure DSRs superseded by
// irreversible Art. 17 erasure.
func (r *GdprRepository) ScrubUserGdprRequestsForErasure(
	ctx context.Context,
	db DBTX,
	userID uuid.UserID,
	excludeRequestID uuid.UUID,
	closedReason string,
	now time.Time,
) (int64, error) {
	if db == nil {
		db = r.pool
	}
	if userID.IsNil() {
		return 0, fmt.Errorf("%w: user_id must not be nil", domain.ErrInvalidArgument)
	}
	ts := now.UTC()
	const scrubStmtSQL = `
		UPDATE user_admin.gdpr_requests
		SET user_statement_enc = NULL,
		    updated_at = $2
		WHERE user_id = $1
		  AND user_statement_enc IS NOT NULL
	`
	tag, err := db.Exec(ctx, scrubStmtSQL, userID.String(), ts)
	if err != nil {
		return 0, fmt.Errorf("scrub user_statement_enc for erasure: %w", MapPGError(err))
	}
	scrubbed := tag.RowsAffected()

	const listOpenOthersSQL = `
		SELECT id
		FROM user_admin.gdpr_requests
		WHERE user_id = $1
		  AND id <> $2
		  AND status IN ('PENDING', 'IN_PROGRESS')
		FOR UPDATE
	`
	rows, err := db.Query(ctx, listOpenOthersSQL, userID.String(), excludeRequestID.String())
	if err != nil {
		return scrubbed, fmt.Errorf("select open non-erasure gdpr_requests: %w", MapPGError(err))
	}
	var openIDs []uuid.UUID
	for rows.Next() {
		var rawID string
		if scanErr := rows.Scan(&rawID); scanErr != nil {
			rows.Close()
			return scrubbed, fmt.Errorf("scan open non-erasure gdpr_request id: %w", scanErr)
		}
		parsedID, parseErr := uuid.ParseNonNil(rawID)
		if parseErr != nil {
			rows.Close()
			return scrubbed, fmt.Errorf("parse open non-erasure gdpr_request id: %w", parseErr)
		}
		openIDs = append(openIDs, parsedID)
	}
	if iterErr := rows.Err(); iterErr != nil {
		rows.Close()
		return scrubbed, fmt.Errorf("iterate open non-erasure gdpr_requests: %w", iterErr)
	}
	rows.Close()

	for _, id := range openIDs {
		reasonEnc, sealErr := r.sealColumnText(ctx, gdprRequestsTableName, gdprRequestsResolutionCol, id.String(), closedReason)
		if sealErr != nil {
			return scrubbed, sealErr
		}
		const closeSQL = `
			UPDATE user_admin.gdpr_requests
			SET status = 'COMPLETED',
			    resolution_reason_enc = $2,
			    completed_at = $3,
			    updated_at = $3
			WHERE id = $1
			  AND status IN ('PENDING', 'IN_PROGRESS')
		`
		if _, updErr := db.Exec(ctx, closeSQL, id.String(), reasonEnc, ts); updErr != nil {
			return scrubbed, fmt.Errorf("close superseded non-erasure gdpr_request: %w", MapPGError(updErr))
		}
	}

	return scrubbed, nil
}

// ListDueScheduledErasureIDs returns up to limit GRACE_PERIOD ERASURE DSR IDs
// whose execute_after <= now ordered oldest due first (ADR-0025).
func (r *GdprRepository) ListDueScheduledErasureIDs(ctx context.Context, db DBTX, now time.Time, limit int) ([]uuid.UUID, error) {
	if db == nil {
		db = r.pool
	}
	if limit <= 0 {
		return nil, fmt.Errorf("%w: limit must be > 0", domain.ErrInvalidArgument)
	}
	const querySQL = `
		SELECT id
		FROM user_admin.gdpr_requests
		WHERE request_type = 'ERASURE'
		  AND status = 'GRACE_PERIOD'
		  AND execute_after IS NOT NULL
		  AND execute_after <= $1
		ORDER BY execute_after ASC, id ASC
		LIMIT $2
	`
	rows, err := db.Query(ctx, querySQL, now.UTC(), limit)
	if err != nil {
		return nil, fmt.Errorf("list due scheduled erasures: %w", MapPGError(err))
	}
	defer rows.Close()

	ids := make([]uuid.UUID, 0)
	for rows.Next() {
		var rawID string
		if scanErr := rows.Scan(&rawID); scanErr != nil {
			return nil, fmt.Errorf("scan due scheduled erasure id: %w", scanErr)
		}
		parsedID, parseErr := uuid.ParseNonNil(rawID)
		if parseErr != nil {
			return nil, fmt.Errorf("parse due scheduled erasure id: %w", parseErr)
		}
		ids = append(ids, parsedID)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate due scheduled erasures: %w", err)
	}
	return ids, nil
}

// LockDueScheduledErasureForUpdate claims a single due GRACE_PERIOD ERASURE DSR
// with FOR UPDATE SKIP LOCKED so concurrent gdpr-sweep replicas never collide.
func (r *GdprRepository) LockDueScheduledErasureForUpdate(
	ctx context.Context,
	db DBTX,
	requestID uuid.UUID,
	now time.Time,
) (StoredGdprRequest, error) {
	if db == nil {
		db = r.pool
	}
	if requestID.IsNil() {
		return StoredGdprRequest{}, fmt.Errorf("%w: request_id must not be nil", domain.ErrInvalidArgument)
	}
	const querySQL = `
		SELECT
			id, user_id, request_type, status, grounds_code,
			user_statement_enc, resolution_reason_enc, legal_hold_basis,
			requested_by_actor_id, resolved_by_admin_id,
			requested_at, due_at, extended_due_at, execute_after,
			completed_at, updated_at
		FROM user_admin.gdpr_requests
		WHERE id = $1
		  AND request_type = 'ERASURE'
		  AND status = 'GRACE_PERIOD'
		  AND execute_after IS NOT NULL
		  AND execute_after <= $2
		FOR UPDATE SKIP LOCKED
	`
	rec, err := r.scanStoredGdprRequest(ctx, db.QueryRow(ctx, querySQL, requestID.String(), now.UTC()))
	if err != nil {
		return StoredGdprRequest{}, err
	}
	acks, err := r.listRecipientAcksByRequestID(ctx, db, requestID)
	if err != nil {
		return StoredGdprRequest{}, err
	}
	rec.RecipientAcknowledgments = acks
	return rec, nil
}

// PurgeExpiredExportArtifacts wipes payload_enc to NULL and sets purged_at on up
// to limit expired gdpr_export_artifacts (> 72h TTL) using FOR UPDATE SKIP LOCKED.
func (r *GdprRepository) PurgeExpiredExportArtifacts(ctx context.Context, db DBTX, now time.Time, limit int) (int64, error) {
	if db == nil {
		db = r.pool
	}
	if limit <= 0 {
		return 0, fmt.Errorf("%w: limit must be > 0", domain.ErrInvalidArgument)
	}
	const purgeSQL = `
		WITH stale AS (
			SELECT id
			FROM user_admin.gdpr_export_artifacts
			WHERE purged_at IS NULL
			  AND expires_at <= $1
			ORDER BY expires_at ASC, id ASC
			LIMIT $2
			FOR UPDATE SKIP LOCKED
		)
		UPDATE user_admin.gdpr_export_artifacts AS a
		SET payload_enc = NULL,
		    payload_sha384 = NULL,
		    payload_size_bytes = NULL,
		    purged_at = $1
		FROM stale
		WHERE a.id = stale.id
	`
	tag, err := db.Exec(ctx, purgeSQL, now.UTC(), limit)
	if err != nil {
		return 0, fmt.Errorf("purge expired gdpr_export_artifacts: %w", MapPGError(err))
	}
	return tag.RowsAffected(), nil
}

// CollectGdprSLAMetrics returns strictly aggregate counts grouped by
// (request_type, status) and overdue open request count for low-cardinality
// Prometheus observability (ADR-0025).
func (r *GdprRepository) CollectGdprSLAMetrics(ctx context.Context, db DBTX, now time.Time) (GdprSLAMetricCounts, error) {
	if db == nil {
		db = r.pool
	}
	const groupSQL = `
		SELECT request_type, status, COUNT(*)
		FROM user_admin.gdpr_requests
		GROUP BY request_type, status
		ORDER BY request_type ASC, status ASC
	`
	rows, err := db.Query(ctx, groupSQL)
	if err != nil {
		return GdprSLAMetricCounts{}, fmt.Errorf("collect gdpr request status counts: %w", MapPGError(err))
	}
	counts := make([]GdprRequestStatusCount, 0)
	for rows.Next() {
		var (
			rawType   string
			rawStatus string
			cnt       int64
		)
		if scanErr := rows.Scan(&rawType, &rawStatus, &cnt); scanErr != nil {
			rows.Close()
			return GdprSLAMetricCounts{}, fmt.Errorf("scan gdpr status count: %w", scanErr)
		}
		counts = append(counts, GdprRequestStatusCount{
			Type:   domain.GdprRequestType(rawType),
			Status: domain.GdprRequestStatus(rawStatus),
			Count:  cnt,
		})
	}
	if iterErr := rows.Err(); iterErr != nil {
		rows.Close()
		return GdprSLAMetricCounts{}, fmt.Errorf("iterate gdpr status counts: %w", iterErr)
	}
	rows.Close()

	const overdueSQL = `
		SELECT COUNT(*)
		FROM user_admin.gdpr_requests
		WHERE status IN ('PENDING', 'IN_PROGRESS', 'GRACE_PERIOD')
		  AND COALESCE(extended_due_at, due_at) < $1
	`
	var overdue int64
	if err := db.QueryRow(ctx, overdueSQL, now.UTC()).Scan(&overdue); err != nil {
		return GdprSLAMetricCounts{}, fmt.Errorf("count overdue gdpr_requests: %w", MapPGError(err))
	}

	return GdprSLAMetricCounts{
		StatusCounts: counts,
		OverdueCount: overdue,
	}, nil
}

// CountPendingSweepCandidates inspects pending Art. 5(1)(e) retention purges
// and due Art. 17 scheduled erasures read-only without mutating any rows or
// Prometheus gauges (used by `user-admin gdpr-sweep --dry-run`, ADR-0025).
func (r *GdprRepository) CountPendingSweepCandidates(
	ctx context.Context,
	db DBTX,
	cutoffs GdprSweepCutoffs,
) (GdprSweepCandidateCounts, error) {
	if db == nil {
		db = r.pool
	}
	now := cutoffs.Now.UTC()
	tokenCutoff := cutoffs.TokenCutoff.UTC()
	sessionCutoff := cutoffs.SessionCutoff.UTC()
	noteCutoff := cutoffs.NoteCutoff.UTC()

	const countSQL = `
		SELECT
			(SELECT COUNT(*)
			 FROM user_admin.gdpr_requests
			 WHERE request_type = 'ERASURE'
			   AND status = 'GRACE_PERIOD'
			   AND execute_after IS NOT NULL
			   AND execute_after <= $1) AS due_erasures,
			(SELECT COUNT(*)
			 FROM user_admin.gdpr_export_artifacts
			 WHERE purged_at IS NULL
			   AND expires_at <= $1) AS expired_exports,
			(
				(SELECT COUNT(*) FROM user_admin.email_verification_tokens WHERE expires_at <= $2)
				+ (SELECT COUNT(*) FROM user_admin.password_reset_tokens WHERE expires_at <= $2)
				+ (SELECT COUNT(*) FROM user_admin.email_change_tokens WHERE expires_at <= $2)
			) AS expired_tokens,
			(SELECT COUNT(*)
			 FROM user_admin.sessions
			 WHERE (revoked_at IS NOT NULL AND revoked_at <= $3)
			    OR (revoked_at IS NULL AND expires_at <= $3)) AS expired_sessions,
			(SELECT COUNT(*)
			 FROM user_admin.group_invitations
			 WHERE status = 'PENDING'
			   AND expires_at <= $1) AS stale_invitations,
			(SELECT COUNT(*)
			 FROM user_admin.gm_promotion_requests
			 WHERE status IN ('APPROVED', 'REJECTED', 'CANCELLED', 'EXPIRED')
			   AND COALESCE(decided_at, expires_at) <= $4
			   AND (request_note_enc IS NOT NULL OR decision_reason_enc IS NOT NULL)) AS expired_notes,
			(SELECT COUNT(*)
			 FROM user_admin.user_bans
			 WHERE retention_expires_at IS NOT NULL
			   AND retention_expires_at <= $1) AS expired_ban_holds
	`

	var counts GdprSweepCandidateCounts
	if err := db.QueryRow(ctx, countSQL, now, tokenCutoff, sessionCutoff, noteCutoff).Scan(
		&counts.DueErasures,
		&counts.ExpiredExportArtifacts,
		&counts.ExpiredTokens,
		&counts.ExpiredSessions,
		&counts.StaleInvitations,
		&counts.ExpiredPromotionNotes,
		&counts.ExpiredBanHolds,
	); err != nil {
		return GdprSweepCandidateCounts{}, fmt.Errorf("count pending gdpr-sweep candidates: %w", MapPGError(err))
	}
	return counts, nil
}

// WithSweepAdvisoryLock acquires a session-level PostgreSQL advisory lock on a
// pinned *pgxpool.Conn for lockID, invokes fn while holding that lock (skipping
// execution without error if another replica holds it), and releases the lock
// on the exact same connection before returning the connection to the pool.
func (r *GdprRepository) WithSweepAdvisoryLock(
	ctx context.Context,
	lockID int64,
	fn func(ctx context.Context) error,
) (acquired bool, err error) {
	if r == nil || r.acquireConn == nil {
		return false, fmt.Errorf("%w: postgres pool is nil", domain.ErrInvalidArgument)
	}
	if fn == nil {
		return false, fmt.Errorf("%w: sweep callback is nil", domain.ErrInvalidArgument)
	}

	conn, err := r.acquireConn(ctx)
	if err != nil {
		return false, fmt.Errorf("acquire pgx connection for gdpr-sweep advisory lock: %w", err)
	}
	defer conn.Release()

	var ok bool
	if err := conn.QueryRow(ctx, `SELECT pg_try_advisory_lock($1)`, lockID).Scan(&ok); err != nil {
		return false, fmt.Errorf("acquire gdpr-sweep advisory lock: %w", MapPGError(err))
	}
	if !ok {
		return false, nil
	}
	defer func() {
		unlockCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		var unlocked bool
		_ = conn.QueryRow(unlockCtx, `SELECT pg_advisory_unlock($1)`, lockID).Scan(&unlocked) //nolint:errcheck // best-effort unlock on pinned conn before Release
	}()

	return true, fn(ctx)
}

// GetExportArtifactByRequestID fetches the 1:1 gdpr_export_artifacts row for
// requestID.
func (r *GdprRepository) GetExportArtifactByRequestID(ctx context.Context, db DBTX, requestID uuid.UUID) (StoredGdprExportArtifact, error) {
	if db == nil {
		db = r.pool
	}
	if requestID.IsNil() {
		return StoredGdprExportArtifact{}, fmt.Errorf("%w: request_id must not be nil", domain.ErrInvalidArgument)
	}
	const querySQL = `
		SELECT
			id, request_id, user_id, export_format, export_schema_version,
			included_contexts_json, payload_enc, payload_sha384, payload_size_bytes,
			generated_at, expires_at, downloaded_at, purged_at
		FROM user_admin.gdpr_export_artifacts
		WHERE request_id = $1
	`
	return scanStoredExportArtifact(db.QueryRow(ctx, querySQL, requestID.String()))
}

// MarkExportArtifactDownloaded stamps downloaded_at on an unpurged, unexpired
// artifact owned by userID and returns the persisted UTC timestamp.
func (r *GdprRepository) MarkExportArtifactDownloaded(
	ctx context.Context,
	db DBTX,
	artifactID uuid.UUID,
	userID uuid.UserID,
	downloadedAt time.Time,
) (time.Time, error) {
	if db == nil {
		db = r.pool
	}
	if artifactID.IsNil() || userID.IsNil() {
		return time.Time{}, fmt.Errorf("%w: artifact_id and user_id are required", domain.ErrInvalidArgument)
	}
	ts := downloadedAt.UTC()
	if ts.IsZero() {
		ts = time.Now().UTC()
	}
	const updateSQL = `
		UPDATE user_admin.gdpr_export_artifacts
		SET downloaded_at = $3
		WHERE id = $1
		  AND user_id = $2
		  AND purged_at IS NULL
		  AND expires_at > $3
		RETURNING downloaded_at
	`
	var recorded time.Time
	err := db.QueryRow(ctx, updateSQL, artifactID.String(), userID.String(), ts).Scan(&recorded)
	if errors.Is(err, pgx.ErrNoRows) {
		return time.Time{}, domain.ErrNotFound
	}
	if err != nil {
		return time.Time{}, fmt.Errorf("mark gdpr_export_artifacts downloaded: %w", MapPGError(err))
	}
	return recorded.UTC(), nil
}

// CollectUserAdminExportSnapshot gathers sanitized personal data for userID
// across user_admin.* tables while strictly excluding secret hashes, MFA seeds,
// token digests, and third-party PII (GDPR Art. 15(4), Art. 20(4)).
func (r *GdprRepository) CollectUserAdminExportSnapshot(
	ctx context.Context,
	db DBTX,
	userID uuid.UserID,
) (UserAdminExportSnapshot, error) {
	if db == nil {
		db = r.pool
	}
	if userID.IsNil() {
		return UserAdminExportSnapshot{}, fmt.Errorf("%w: user_id must not be nil", domain.ErrInvalidArgument)
	}

	var out UserAdminExportSnapshot
	steps := []func() error{
		func() error {
			var err error
			out.MFAFactors, err = r.listMFAFactorsForExport(ctx, db, userID)
			return err
		},
		func() error {
			var err error
			out.RecoveryCodesRemainingCount, err = r.countUnusedRecoveryCodes(ctx, db, userID)
			return err
		},
		func() error {
			var err error
			out.Sessions, err = r.listSessionsForExport(ctx, db, userID)
			return err
		},
		func() error {
			var err error
			out.GdprRequests, err = r.listGdprRequestsForExport(ctx, db, userID)
			return err
		},
		func() error {
			var err error
			out.GroupMemberships, err = r.listGroupMembershipsForExport(ctx, db, userID)
			return err
		},
		func() error {
			var err error
			out.GmPromotions, err = r.listGmPromotionsForExport(ctx, db, userID)
			return err
		},
		func() error {
			var err error
			out.UserBans, err = r.listUserBansForExport(ctx, db, userID)
			return err
		},
		func() error {
			var err error
			out.AuditLogs, err = r.listAuditLogsForExport(ctx, db, userID)
			return err
		},
	}
	for _, step := range steps {
		if err := step(); err != nil {
			return UserAdminExportSnapshot{}, err
		}
	}
	return out, nil
}

func (r *GdprRepository) listMFAFactorsForExport(ctx context.Context, db DBTX, userID uuid.UserID) ([]ExportMFAFactor, error) {
	const querySQL = `
		SELECT id, method, verified_at, created_at
		FROM user_admin.mfa_credentials
		WHERE user_id = $1
		ORDER BY created_at ASC, id ASC
	`
	rows, err := db.Query(ctx, querySQL, userID.String())
	if err != nil {
		return nil, fmt.Errorf("select mfa_credentials for export: %w", MapPGError(err))
	}
	defer rows.Close()

	out := make([]ExportMFAFactor, 0)
	for rows.Next() {
		var (
			rawID      string
			rawMethod  string
			verifiedAt *time.Time
			createdAt  time.Time
		)
		if scanErr := rows.Scan(&rawID, &rawMethod, &verifiedAt, &createdAt); scanErr != nil {
			return nil, fmt.Errorf("scan mfa_credentials for export: %w", scanErr)
		}
		id, err := uuid.ParseNonNil(rawID)
		if err != nil {
			return nil, fmt.Errorf("parse mfa credential id: %w", err)
		}
		out = append(out, ExportMFAFactor{
			ID:         id,
			Method:     domain.MFAMethod(rawMethod),
			VerifiedAt: utcTimePtr(verifiedAt),
			CreatedAt:  createdAt.UTC(),
		})
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate mfa_credentials for export: %w", err)
	}
	return out, nil
}

func (r *GdprRepository) countUnusedRecoveryCodes(ctx context.Context, db DBTX, userID uuid.UserID) (int, error) {
	const countSQL = `
		SELECT COUNT(*)
		FROM user_admin.mfa_recovery_codes
		WHERE user_id = $1
		  AND used_at IS NULL
	`
	var count int
	if err := db.QueryRow(ctx, countSQL, userID.String()).Scan(&count); err != nil {
		return 0, fmt.Errorf("count mfa_recovery_codes for export: %w", MapPGError(err))
	}
	return count, nil
}

func (r *GdprRepository) listSessionsForExport(ctx context.Context, db DBTX, userID uuid.UserID) ([]ExportSessionRecord, error) {
	const querySQL = `
		SELECT
			id, session_scope, ip_prefix_enc, mfa_verified_at,
			last_presence_at, expires_at, revoked_at, revoked_reason, created_at
		FROM user_admin.sessions
		WHERE user_id = $1
		ORDER BY created_at ASC, id ASC
		LIMIT $2
	`
	rows, err := db.Query(ctx, querySQL, userID.String(), defaultSessionExportMaxRows)
	if err != nil {
		return nil, fmt.Errorf("select sessions for export: %w", MapPGError(err))
	}
	defer rows.Close()

	out := make([]ExportSessionRecord, 0)
	for rows.Next() {
		var (
			rawID         string
			rawScope      string
			revokedReason *string
			rec           ExportSessionRecord
		)
		if scanErr := rows.Scan(
			&rawID,
			&rawScope,
			&rec.IPPrefixEnc,
			&rec.MFAVerifiedAt,
			&rec.LastPresenceAt,
			&rec.ExpiresAt,
			&rec.RevokedAt,
			&revokedReason,
			&rec.CreatedAt,
		); scanErr != nil {
			return nil, fmt.Errorf("scan session for export: %w", scanErr)
		}
		id, err := uuid.ParseNonNil(rawID)
		if err != nil {
			return nil, fmt.Errorf("parse session id for export: %w", err)
		}
		rec.ID = id
		rec.Scope = domain.SessionScope(rawScope)
		rec.MFAVerifiedAt = utcTimePtr(rec.MFAVerifiedAt)
		rec.LastPresenceAt = rec.LastPresenceAt.UTC()
		rec.ExpiresAt = rec.ExpiresAt.UTC()
		rec.RevokedAt = utcTimePtr(rec.RevokedAt)
		if revokedReason != nil {
			rec.RevokedReason = *revokedReason
		}
		rec.CreatedAt = rec.CreatedAt.UTC()
		out = append(out, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate sessions for export: %w", err)
	}
	return out, nil
}

func (r *GdprRepository) listGdprRequestsForExport(ctx context.Context, db DBTX, userID uuid.UserID) ([]StoredGdprRequest, error) {
	const querySQL = `
		SELECT
			id, user_id, request_type, status, grounds_code,
			user_statement_enc, resolution_reason_enc, legal_hold_basis,
			requested_by_actor_id, resolved_by_admin_id,
			requested_at, due_at, extended_due_at, execute_after,
			completed_at, updated_at
		FROM user_admin.gdpr_requests
		WHERE user_id = $1
		ORDER BY requested_at ASC, id ASC
		LIMIT $2
	`
	rows, err := db.Query(ctx, querySQL, userID.String(), defaultGdprExportMaxRequests)
	if err != nil {
		return nil, fmt.Errorf("select gdpr_requests for export: %w", MapPGError(err))
	}
	defer rows.Close()

	out := make([]StoredGdprRequest, 0)
	for rows.Next() {
		rec, scanErr := r.scanStoredGdprRequest(ctx, rows)
		if scanErr != nil {
			return nil, scanErr
		}
		out = append(out, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate gdpr_requests for export: %w", err)
	}
	return out, nil
}

func (r *GdprRepository) listGroupMembershipsForExport(ctx context.Context, db DBTX, userID uuid.UserID) ([]ExportGroupMembership, error) {
	const querySQL = `
		SELECT
			gm.id,
			gm.group_id,
			g.name_enc,
			g.status,
			gm.member_role,
			gm.selected_character_id,
			gm.selection_locked_at,
			gm.joined_at,
			gm.removed_at
		FROM user_admin.group_memberships AS gm
		INNER JOIN user_admin.groups AS g ON g.id = gm.group_id
		WHERE gm.user_id = $1
		ORDER BY gm.joined_at ASC, gm.id ASC
	`
	rows, err := db.Query(ctx, querySQL, userID.String())
	if err != nil {
		return nil, fmt.Errorf("select group_memberships for export: %w", MapPGError(err))
	}
	defer rows.Close()

	out := make([]ExportGroupMembership, 0)
	for rows.Next() {
		var (
			rawMemID      string
			rawGroupID    string
			groupNameEnc  []byte
			rawGrpStatus  string
			rawMemberRole string
			charUUIDPG    pgtype.UUID
			selLockedAt   *time.Time
			joinedAt      time.Time
			removedAt     *time.Time
		)
		if scanErr := rows.Scan(
			&rawMemID,
			&rawGroupID,
			&groupNameEnc,
			&rawGrpStatus,
			&rawMemberRole,
			&charUUIDPG,
			&selLockedAt,
			&joinedAt,
			&removedAt,
		); scanErr != nil {
			return nil, fmt.Errorf("scan group_membership for export: %w", scanErr)
		}
		memID, err := uuid.ParseNonNil(rawMemID)
		if err != nil {
			return nil, fmt.Errorf("parse membership id for export: %w", err)
		}
		groupID, err := uuid.ParseGroupID(rawGroupID)
		if err != nil {
			return nil, fmt.Errorf("parse group id for export: %w", err)
		}
		groupName, err := r.openColumnText(ctx, groupsTableName, groupsNameCol, groupID.String(), groupNameEnc)
		if err != nil {
			return nil, err
		}
		selCharID, charErr := charIDPtrFromPG(charUUIDPG)
		if charErr != nil {
			return nil, fmt.Errorf("parse selected_character_id for export: %w", charErr)
		}
		out = append(out, ExportGroupMembership{
			MembershipID:        memID,
			GroupID:             groupID,
			GroupName:           groupName,
			GroupStatus:         domain.GroupStatus(rawGrpStatus),
			MemberRole:          domain.GroupMemberRole(rawMemberRole),
			SelectedCharacterID: selCharID,
			SelectionLockedAt:   utcTimePtr(selLockedAt),
			JoinedAt:            joinedAt.UTC(),
			RemovedAt:           utcTimePtr(removedAt),
		})
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate group_memberships for export: %w", err)
	}
	return out, nil
}

func (r *GdprRepository) listGmPromotionsForExport(ctx context.Context, db DBTX, userID uuid.UserID) ([]ExportGmPromotion, error) {
	// Fetch strictly own outgoing requests (own request_note_enc, excluding third-party decision_reason_enc)
	// and incoming reviewed requests (own decision_reason_enc, excluding requester_user_id and requester note)
	// per GDPR Art. 15(4) & Art. 20(4).
	const querySQL = `
		SELECT
			id,
			CASE WHEN requester_user_id = $1 THEN 'OUTGOING' ELSE 'INCOMING_REVIEWED' END AS direction,
			status,
			CASE WHEN requester_user_id = $1 THEN request_note_enc ELSE NULL END AS own_request_note_enc,
			CASE WHEN target_gm_user_id = $1 THEN decision_reason_enc ELSE NULL END AS own_decision_reason_enc,
			decided_at,
			expires_at,
			created_at
		FROM user_admin.gm_promotion_requests
		WHERE requester_user_id = $1 OR target_gm_user_id = $1
		ORDER BY created_at ASC, id ASC
	`
	rows, err := db.Query(ctx, querySQL, userID.String())
	if err != nil {
		return nil, fmt.Errorf("select gm_promotion_requests for export: %w", MapPGError(err))
	}
	defer rows.Close()

	out := make([]ExportGmPromotion, 0)
	for rows.Next() {
		var (
			rawID       string
			direction   string
			rawStatus   string
			reqNoteEnc  []byte
			decisionEnc []byte
			decidedAt   *time.Time
			expiresAt   time.Time
			createdAt   time.Time
		)
		if scanErr := rows.Scan(
			&rawID,
			&direction,
			&rawStatus,
			&reqNoteEnc,
			&decisionEnc,
			&decidedAt,
			&expiresAt,
			&createdAt,
		); scanErr != nil {
			return nil, fmt.Errorf("scan gm_promotion_request for export: %w", scanErr)
		}
		reqID, err := uuid.ParseNonNil(rawID)
		if err != nil {
			return nil, fmt.Errorf("parse gm_promotion_request id: %w", err)
		}
		decisionReason, err := r.openColumnText(ctx, gmPromotionsTableName, gmPromotionsDecisionReasonCol, reqID.String(), decisionEnc)
		if err != nil {
			return nil, err
		}
		out = append(out, ExportGmPromotion{
			RequestID:      reqID,
			Direction:      direction,
			Status:         domain.GmPromotionStatus(rawStatus),
			RequestNoteEnc: reqNoteEnc,
			DecisionReason: decisionReason,
			DecidedAt:      utcTimePtr(decidedAt),
			ExpiresAt:      expiresAt.UTC(),
			CreatedAt:      createdAt.UTC(),
		})
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate gm_promotion_requests for export: %w", err)
	}
	return out, nil
}

func (r *GdprRepository) listUserBansForExport(ctx context.Context, db DBTX, userID uuid.UserID) ([]domain.UserBan, error) {
	const querySQL = `
		SELECT
			id, prior_role, reason_enc, banned_at, retention_expires_at, lifted_at, lift_reason_enc
		FROM user_admin.user_bans
		WHERE user_id = $1
		ORDER BY banned_at ASC, id ASC
	`
	rows, err := db.Query(ctx, querySQL, userID.String())
	if err != nil {
		return nil, fmt.Errorf("select user_bans for export: %w", MapPGError(err))
	}
	defer rows.Close()

	out := make([]domain.UserBan, 0)
	for rows.Next() {
		var (
			rawID          string
			rawPriorRole   string
			reasonEnc      []byte
			bannedAt       time.Time
			retentionUntil *time.Time
			liftedAt       *time.Time
			liftReasonEnc  []byte
		)
		if scanErr := rows.Scan(
			&rawID,
			&rawPriorRole,
			&reasonEnc,
			&bannedAt,
			&retentionUntil,
			&liftedAt,
			&liftReasonEnc,
		); scanErr != nil {
			return nil, fmt.Errorf("scan user_bans for export: %w", scanErr)
		}
		banID, err := uuid.ParseNonNil(rawID)
		if err != nil {
			return nil, fmt.Errorf("parse user_ban id: %w", err)
		}
		reason, err := r.openColumnText(ctx, userBansTableName, userBansReasonCol, banID.String(), reasonEnc)
		if err != nil {
			return nil, err
		}
		liftReason, err := r.openColumnText(ctx, userBansTableName, userBansLiftReasonCol, banID.String(), liftReasonEnc)
		if err != nil {
			return nil, err
		}
		out = append(out, domain.UserBan{
			ID:                 banID,
			UserID:             userID,
			PriorRole:          domain.Role(rawPriorRole),
			Reason:             reason,
			BannedAt:           bannedAt.UTC(),
			RetentionExpiresAt: utcTimePtr(retentionUntil),
			LiftedAt:           utcTimePtr(liftedAt),
			LiftReason:         liftReason,
		})
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate user_bans for export: %w", err)
	}
	return out, nil
}

func (r *GdprRepository) listAuditLogsForExport(ctx context.Context, db DBTX, userID uuid.UserID) ([]ExportAuditRecord, error) {
	const querySQL = `
		SELECT
			id, occurred_at, action, target_type, target_id, group_id,
			service_version, old_state_enc, new_state_enc, metadata_enc
		FROM user_admin.audit_logs
		WHERE actor_user_id = $1
		ORDER BY occurred_at ASC, id ASC
		LIMIT $2
	`
	rows, err := db.Query(ctx, querySQL, userID.String(), defaultAuditSummaryMaxRows)
	if err != nil {
		return nil, fmt.Errorf("select audit_logs for export: %w", MapPGError(err))
	}
	defer rows.Close()

	out := make([]ExportAuditRecord, 0)
	for rows.Next() {
		var (
			rawID      string
			occurredAt time.Time
			action     string
			targetType string
			targetRaw  *string
			groupRaw   *string
			svcVersion string
			oldEnc     []byte
			newEnc     []byte
			metaEnc    []byte
		)
		if scanErr := rows.Scan(
			&rawID,
			&occurredAt,
			&action,
			&targetType,
			&targetRaw,
			&groupRaw,
			&svcVersion,
			&oldEnc,
			&newEnc,
			&metaEnc,
		); scanErr != nil {
			return nil, fmt.Errorf("scan audit_logs for export: %w", scanErr)
		}
		auditID, err := uuid.ParseNonNil(rawID)
		if err != nil {
			return nil, fmt.Errorf("parse audit id: %w", err)
		}
		targetID, err := parseOptionalUUID(targetRaw)
		if err != nil {
			return nil, fmt.Errorf("parse audit target_id: %w", err)
		}
		var groupID *uuid.GroupID
		if groupRaw != nil && *groupRaw != "" {
			parsedGrp, grpErr := uuid.ParseGroupID(*groupRaw)
			if grpErr != nil {
				return nil, fmt.Errorf("parse audit group_id: %w", grpErr)
			}
			groupID = &parsedGrp
		}
		states, err := r.audits.OpenStates(ctx, auditID, oldEnc, newEnc, metaEnc)
		if err != nil {
			return nil, err
		}
		out = append(out, ExportAuditRecord{
			ID:             auditID,
			OccurredAt:     occurredAt.UTC(),
			Action:         action,
			TargetType:     targetType,
			TargetID:       targetID,
			GroupID:        groupID,
			ServiceVersion: svcVersion,
			OldState:       states.OldState,
			NewState:       states.NewState,
			Metadata:       states.Metadata,
		})
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate audit_logs for export: %w", err)
	}
	return out, nil
}

func (r *GdprRepository) listRecipientAcksByRequestID(ctx context.Context, db DBTX, requestID uuid.UUID) ([]domain.GdprRecipientAcknowledgment, error) {
	const querySQL = `
		SELECT request_id, recipient_service, status, service_version, acknowledged_at, updated_at
		FROM user_admin.gdpr_recipient_acknowledgments
		WHERE request_id = $1
		ORDER BY recipient_service ASC
	`
	rows, err := db.Query(ctx, querySQL, requestID.String())
	if err != nil {
		return nil, fmt.Errorf("select gdpr_recipient_acknowledgments: %w", MapPGError(err))
	}
	defer rows.Close()

	out := make([]domain.GdprRecipientAcknowledgment, 0)
	for rows.Next() {
		var (
			rawReqID   string
			rawService string
			rawStatus  string
			svcVer     *string
			ackAt      *time.Time
			updatedAt  time.Time
		)
		if scanErr := rows.Scan(&rawReqID, &rawService, &rawStatus, &svcVer, &ackAt, &updatedAt); scanErr != nil {
			return nil, fmt.Errorf("scan gdpr_recipient_acknowledgments: %w", scanErr)
		}
		parsedReqID, err := uuid.ParseNonNil(rawReqID)
		if err != nil {
			return nil, fmt.Errorf("parse ack request_id: %w", err)
		}
		ver := ""
		if svcVer != nil {
			ver = *svcVer
		}
		out = append(out, domain.GdprRecipientAcknowledgment{
			RequestID:        parsedReqID,
			RecipientService: rawService,
			Status:           domain.GdprRecipientAckStatus(rawStatus),
			ServiceVersion:   ver,
			AcknowledgedAt:   utcTimePtr(ackAt),
			UpdatedAt:        updatedAt.UTC(),
		})
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate gdpr_recipient_acknowledgments: %w", err)
	}
	return out, nil
}

func (r *GdprRepository) scanStoredGdprRequest(ctx context.Context, row pgx.Row) (StoredGdprRequest, error) {
	var (
		rawID         string
		rawUserID     string
		rawType       string
		rawStatus     string
		groundsCode   *string
		stmtEnc       []byte
		resReasonEnc  []byte
		legalHoldRaw  *string
		rawReqActorID string
		rawAdminID    *string
		requestedAt   time.Time
		dueAt         time.Time
		extendedDueAt *time.Time
		executeAfter  *time.Time
		completedAt   *time.Time
		updatedAt     time.Time
	)
	err := row.Scan(
		&rawID,
		&rawUserID,
		&rawType,
		&rawStatus,
		&groundsCode,
		&stmtEnc,
		&resReasonEnc,
		&legalHoldRaw,
		&rawReqActorID,
		&rawAdminID,
		&requestedAt,
		&dueAt,
		&extendedDueAt,
		&executeAfter,
		&completedAt,
		&updatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return StoredGdprRequest{}, domain.ErrNotFound
	}
	if err != nil {
		return StoredGdprRequest{}, fmt.Errorf("scan user_admin.gdpr_requests: %w", MapPGError(err))
	}

	id, err := uuid.ParseNonNil(rawID)
	if err != nil {
		return StoredGdprRequest{}, fmt.Errorf("parse gdpr_requests id: %w", err)
	}
	userID, err := uuid.ParseUserID(rawUserID)
	if err != nil {
		return StoredGdprRequest{}, fmt.Errorf("parse gdpr_requests user_id: %w", err)
	}
	reqActorID, err := uuid.ParseUserID(rawReqActorID)
	if err != nil {
		return StoredGdprRequest{}, fmt.Errorf("parse gdpr_requests requested_by_actor_id: %w", err)
	}
	adminID, err := parseOptionalUserID(rawAdminID)
	if err != nil {
		return StoredGdprRequest{}, fmt.Errorf("parse gdpr_requests resolved_by_admin_id: %w", err)
	}

	var legalHoldPtr *domain.LegalHoldBasis
	if legalHoldRaw != nil && *legalHoldRaw != "" {
		b := domain.LegalHoldBasis(*legalHoldRaw)
		legalHoldPtr = &b
	}
	grounds := ""
	if groundsCode != nil {
		grounds = *groundsCode
	}
	resolutionReason, err := r.openColumnText(ctx, gdprRequestsTableName, gdprRequestsResolutionCol, id.String(), resReasonEnc)
	if err != nil {
		return StoredGdprRequest{}, err
	}

	return StoredGdprRequest{
		ID:                 id,
		UserID:             userID,
		Type:               domain.GdprRequestType(rawType),
		Status:             domain.GdprRequestStatus(rawStatus),
		GroundsCode:        grounds,
		UserStatementEnc:   stmtEnc,
		ResolutionReason:   resolutionReason,
		LegalHoldBasis:     legalHoldPtr,
		RequestedByActorID: reqActorID,
		ResolvedByAdminID:  adminID,
		RequestedAt:        requestedAt.UTC(),
		DueAt:              dueAt.UTC(),
		ExtendedDueAt:      utcTimePtr(extendedDueAt),
		ExecuteAfter:       utcTimePtr(executeAfter),
		CompletedAt:        utcTimePtr(completedAt),
		UpdatedAt:          updatedAt.UTC(),
	}, nil
}

func scanStoredExportArtifact(row pgx.Row) (StoredGdprExportArtifact, error) {
	var (
		rawID           string
		rawReqID        string
		rawUserID       string
		contextsJSONRaw []byte
		sha384Ptr       *string
		sizePtr         *int64
		art             StoredGdprExportArtifact
	)
	err := row.Scan(
		&rawID,
		&rawReqID,
		&rawUserID,
		&art.ExportFormat,
		&art.ExportSchemaVersion,
		&contextsJSONRaw,
		&art.PayloadEnc,
		&sha384Ptr,
		&sizePtr,
		&art.GeneratedAt,
		&art.ExpiresAt,
		&art.DownloadedAt,
		&art.PurgedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return StoredGdprExportArtifact{}, domain.ErrNotFound
	}
	if err != nil {
		return StoredGdprExportArtifact{}, fmt.Errorf("scan user_admin.gdpr_export_artifacts: %w", MapPGError(err))
	}

	id, err := uuid.ParseNonNil(rawID)
	if err != nil {
		return StoredGdprExportArtifact{}, fmt.Errorf("parse artifact id: %w", err)
	}
	reqID, err := uuid.ParseNonNil(rawReqID)
	if err != nil {
		return StoredGdprExportArtifact{}, fmt.Errorf("parse artifact request_id: %w", err)
	}
	userID, err := uuid.ParseUserID(rawUserID)
	if err != nil {
		return StoredGdprExportArtifact{}, fmt.Errorf("parse artifact user_id: %w", err)
	}
	var contexts []string
	if len(contextsJSONRaw) > 0 {
		if unmarshalErr := json.Unmarshal(contextsJSONRaw, &contexts); unmarshalErr != nil {
			return StoredGdprExportArtifact{}, fmt.Errorf("unmarshal included_contexts_json: %w", unmarshalErr)
		}
	}
	if sha384Ptr != nil {
		art.PayloadSHA384 = *sha384Ptr
	}
	if sizePtr != nil {
		art.PayloadSizeBytes = *sizePtr
	}
	art.ID = id
	art.RequestID = reqID
	art.UserID = userID
	art.IncludedContexts = contexts
	art.GeneratedAt = art.GeneratedAt.UTC()
	art.ExpiresAt = art.ExpiresAt.UTC()
	art.DownloadedAt = utcTimePtr(art.DownloadedAt)
	art.PurgedAt = utcTimePtr(art.PurgedAt)
	return art, nil
}

func (r *GdprRepository) sealColumnText(ctx context.Context, table, column, rowID, plaintext string) ([]byte, error) {
	aad := crypto.ColumnAAD(schemaName, table, column, rowID)
	sealed, err := r.keyRing.Seal(ctx, aad, []byte(plaintext))
	if err != nil {
		return nil, fmt.Errorf("seal %s.%s: %w", table, column, err)
	}
	return sealed, nil
}

func (r *GdprRepository) openColumnText(ctx context.Context, table, column, rowID string, ciphertext []byte) (string, error) {
	if len(ciphertext) == 0 {
		return "", nil
	}
	aad := crypto.ColumnAAD(schemaName, table, column, rowID)
	plain, err := r.keyRing.Open(ctx, aad, ciphertext)
	if err != nil {
		return "", fmt.Errorf("open %s.%s: %w", table, column, err)
	}
	return string(plain), nil
}

func parseOptionalUUID(raw *string) (*uuid.UUID, error) {
	if raw == nil || *raw == "" {
		return nil, nil
	}
	parsed, err := uuid.ParseNonNil(*raw)
	if err != nil {
		return nil, err
	}
	return &parsed, nil
}
