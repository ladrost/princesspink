// SPDX-License-Identifier: BSD-3-Clause

package domain

import (
	"fmt"
	"strings"
	"time"

	"github.com/ladrost/princesspink/libs/uuid"
)

// User represents a canonical identity record in user_admin.users.
// Sensitive attributes (email, display_name, password hash) are persisted
// encrypted at rest using per-user or schema DEKs (ADR-0024, ADR-0025).
type User struct {
	// CreatedAt is the UTC creation timestamp.
	CreatedAt time.Time

	// UpdatedAt is the UTC last modification timestamp.
	UpdatedAt time.Time

	// Email is the normalized email address decrypted strictly at authorized boundaries.
	Email string

	// DisplayName is the user's non-violent, non-explicit display name.
	DisplayName string

	// Role is the user's single mutually exclusive platform role.
	Role Role

	// Status is the current account lifecycle state.
	Status AccountStatus

	// ErasedAt records when irreversible GDPR Art. 17 erasure completed (non-nil iff Status == DELETED).
	ErasedAt *time.Time

	// EmailVerifiedAt records when the user verified their email address.
	EmailVerifiedAt *time.Time

	// LockedUntil records the UTC deadline for an active login lockout.
	LockedUntil *time.Time

	// ID is the permanent RFC 9562 UUIDv7 identifier of the user.
	ID uuid.UserID

	// FailedLoginAttempts tracks consecutive failed login attempts for progressive lockout.
	FailedLoginAttempts int16

	// MustChangePassword requires password rotation prior to full access.
	MustChangePassword bool

	// MFAEnabled reports whether at least one verified MFA factor is enrolled.
	MFAEnabled bool
}

// UserErasureKey represents a per-user quantum-safe PII encryption key entry
// stored in user_admin.user_erasure_keys (ADR-0025).
type UserErasureKey struct {
	// UserID references user_admin.users(id).
	UserID uuid.UserID

	// WrapAlg identifies the hybrid PQ key-wrapping algorithm.
	WrapAlg string

	// Status indicates whether the per-user DEK is ACTIVE or permanently SHREDDED.
	Status ErasureKeyStatus

	// CreatedAt is the UTC creation timestamp.
	CreatedAt time.Time

	// ShreddedAt records when the key was irreversibly destroyed.
	ShreddedAt *time.Time
}

// UserConsent represents an immutable Art. 7(1) / Art. 8 proof-of-consent entry
// stored in append-only user_admin.user_consents (ADR-0025).
type UserConsent struct {
	// ID is the UUIDv7 primary key of the consent entry.
	ID uuid.UUID

	// UserID references user_admin.users(id).
	UserID uuid.UserID

	// Purpose identifies the consent or transparency receipt category.
	Purpose ConsentPurpose

	// Granted indicates whether consent or attestation was granted (true) or withdrawn (false).
	Granted bool

	// PolicyVersion records the Privacy Policy version acknowledged.
	PolicyVersion string

	// PolicyContentSHA384 records the SHA-384 hex digest of the acknowledged policy text.
	PolicyContentSHA384 string

	// Source identifies the channel through which the record was captured.
	Source ConsentSource

	// RecordedAt is the UTC timestamp when the consent event was recorded.
	RecordedAt time.Time
}

// SystemState represents the sealed singleton row in user_admin.system_state (ADR-0017).
type SystemState struct {
	// BootstrapCompletedAt is the UTC timestamp when initial setup sealed system_state.
	BootstrapCompletedAt time.Time

	// InitialSystemAdminID is the UUIDv7 of the setup-provisioned SYSTEM_ADMIN.
	InitialSystemAdminID uuid.UserID

	// BootstrapServiceVersion records the user-admin SemVer that sealed setup.
	BootstrapServiceVersion string

	// Environment records the deployment tier ("local", "dev", "staging", or "prod").
	Environment string

	// InitialGMNominatedAt records when the initial GAME_MASTER was nominated.
	InitialGMNominatedAt *time.Time

	// InitialGMUserID is the UUIDv7 of the initially nominated GAME_MASTER.
	InitialGMUserID *uuid.UserID
}

// Session represents a refresh-token session row in user_admin.sessions (ADR-0010, ADR-0018, ADR-0025).
type Session struct {
	// ID is the UUIDv7 identifier of the session.
	ID uuid.UUID

	// UserID references user_admin.users(id).
	UserID uuid.UserID

	// TokenFamilyID groups rotated refresh tokens for reuse detection.
	TokenFamilyID uuid.UUID

	// Scope defines whether the session has FULL, BOOTSTRAP_ONBOARDING_ONLY, or PRIVACY_ONLY access.
	Scope SessionScope

	// MFAVerifiedAt records the latest MFA verification timestamp for <= 5 min step-up checks.
	MFAVerifiedAt *time.Time

	// LastPresenceAt records the latest active Eco Modus presence heartbeat.
	LastPresenceAt time.Time

	// ExpiresAt is the UTC session expiration timestamp.
	ExpiresAt time.Time

	// RevokedAt records when the session was revoked, if applicable.
	RevokedAt *time.Time

	// RevokedReason records the bounded non-PII reason for revocation.
	RevokedReason string

	// CreatedAt is the UTC creation timestamp.
	CreatedAt time.Time
}

// GmPromotionRequest represents a peer PLAYER -> GAME_MASTER promotion request
// persisted in user_admin.gm_promotion_requests (ADR-0010).
type GmPromotionRequest struct {
	// ID is the UUIDv7 primary key of the promotion request.
	ID uuid.UUID

	// RequesterUserID is the active PLAYER requesting promotion.
	RequesterUserID uuid.UserID

	// TargetGMUserID is the existing active GAME_MASTER asked to review the request.
	TargetGMUserID uuid.UserID

	// Status is the current workflow state of the request.
	Status GmPromotionStatus

	// RequestNote is the requester's decrypted non-explicit rationale note
	// (sealed at rest under the requester's per-user PII DEK; empty if shredded).
	RequestNote string

	// DecisionReason is the reviewing GM's decrypted optional decision rationale.
	DecisionReason string

	// DecidedAt records when the target GM resolved the request.
	DecidedAt *time.Time

	// ExpiresAt is the UTC review deadline.
	ExpiresAt time.Time

	// CreatedAt is the UTC creation timestamp.
	CreatedAt time.Time
}

// UserBan represents an immutable governance ban record in user_admin.user_bans (ADR-0010, ADR-0025).
type UserBan struct {
	// ID is the UUIDv7 primary key of the ban record.
	ID uuid.UUID

	// UserID is the banned account UUIDv7.
	UserID uuid.UserID

	// BannedByAdminID is the MFA-verified SYSTEM_ADMIN who enacted the ban.
	BannedByAdminID uuid.UserID

	// PriorRole records the user's role immediately prior to banning.
	PriorRole Role

	// Reason is the decrypted mandatory administrative ban rationale.
	Reason string

	// BannedAt is the UTC timestamp when the ban took effect.
	BannedAt time.Time

	// RetentionExpiresAt bounds optional post-erasure Art. 17(3)(e) legal-hold retention.
	RetentionExpiresAt *time.Time

	// LiftedAt records when the ban was lifted, if unbanned.
	LiftedAt *time.Time

	// LiftedByAdminID records the SYSTEM_ADMIN who lifted the ban.
	LiftedByAdminID *uuid.UserID

	// LiftReason is the decrypted administrative rationale for lifting the ban.
	LiftReason string
}

// GdprRequest represents a statutory Chapter III Data-Subject Request tracked
// in user_admin.gdpr_requests (ADR-0025).
type GdprRequest struct {
	// ID is the UUIDv7 primary key of the DSR.
	ID uuid.UUID

	// UserID is the data subject's UUIDv7.
	UserID uuid.UserID

	// Type classifies the statutory GDPR right invoked.
	Type GdprRequestType

	// Status tracks the DSR workflow state.
	Status GdprRequestStatus

	// GroundsCode records a bounded non-PII statutory ground code when applicable.
	GroundsCode string

	// UserStatement is the decrypted requester statement returned strictly to
	// the owning user or authorized administrator (empty once scrubbed).
	UserStatement string

	// ResolutionReason is the decrypted non-PII controller rationale recorded upon resolution.
	ResolutionReason string

	// LegalHoldBasis records any Art. 17(3) statutory exception applied.
	LegalHoldBasis *LegalHoldBasis

	// RequestedByActorID identifies the initiating user or admin actor.
	RequestedByActorID uuid.UserID

	// ResolvedByAdminID identifies the MFA-verified SYSTEM_ADMIN who resolved the DSR.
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
	RecipientAcknowledgments []GdprRecipientAcknowledgment
}

// GdprExportArtifact represents an ephemeral encrypted Art. 15/20 JSON export
// bundle tracked in user_admin.gdpr_export_artifacts (ADR-0025).
type GdprExportArtifact struct {
	// ID is the UUIDv7 primary key of the artifact.
	ID uuid.UUID

	// RequestID references user_admin.gdpr_requests(id).
	RequestID uuid.UUID

	// UserID references user_admin.users(id).
	UserID uuid.UserID

	// ExportFormat identifies the portable encoding format ("JSON_V1").
	ExportFormat string

	// ExportSchemaVersion identifies the export schema version (for example, "princesspink.gdpr.export.v1").
	ExportSchemaVersion string

	// IncludedContexts lists the bounded contexts bundled in this export (for example, ["user_admin"]).
	IncludedContexts []string

	// PayloadSHA384 records the SHA-384 integrity digest of the plaintext JSON export.
	PayloadSHA384 string

	// PayloadSizeBytes records the plaintext JSON export byte size.
	PayloadSizeBytes int64

	// GeneratedAt is the UTC timestamp when the export was generated.
	GeneratedAt time.Time

	// ExpiresAt is the UTC timestamp when payload_enc must be purged (default +72h).
	ExpiresAt time.Time

	// DownloadedAt records when the data subject downloaded the export.
	DownloadedAt *time.Time

	// PurgedAt records when payload_enc was wiped to NULL.
	PurgedAt *time.Time
}

// GdprRecipientAcknowledgment tracks Art. 19 downstream microservice erasure
// or restriction fulfillment in user_admin.gdpr_recipient_acknowledgments (ADR-0025).
type GdprRecipientAcknowledgment struct {
	// RequestID references user_admin.gdpr_requests(id).
	RequestID uuid.UUID

	// RecipientService is the downstream microservice name.
	RecipientService string

	// Status tracks PENDING, ACKNOWLEDGED, or FAILED fulfillment.
	Status GdprRecipientAckStatus

	// ServiceVersion records the downstream microservice SemVer that acknowledged the event.
	ServiceVersion string

	// AcknowledgedAt records when acknowledgment arrived.
	AcknowledgedAt *time.Time

	// UpdatedAt is the UTC last modification timestamp.
	UpdatedAt time.Time
}

// Group represents a campaign Group owned by a managing Game Master in user_admin.groups.
type Group struct {
	// ID is the UUIDv7 primary key of the Group.
	ID uuid.GroupID

	// Name is the decrypted campaign name.
	Name string

	// GameMasterID references the managing GAME_MASTER in user_admin.users(id).
	GameMasterID uuid.UserID

	// Status is the Group lifecycle state (LOBBY, ACTIVE, PAUSED_NO_GM, ARCHIVED).
	Status GroupStatus

	// SimStartDate is the mandatory simulated start date (dd/MM/YYYY, 00:00 h) once ACTIVE.
	SimStartDate *SimDate

	// SimulationConfig carries the validated versioned JSONB campaign rules.
	SimulationConfig SimulationConfig

	// CreatedAt is the UTC creation timestamp.
	CreatedAt time.Time

	// UpdatedAt is the UTC last modification timestamp.
	UpdatedAt time.Time
}

// GroupMembership represents a Player or Game Master membership row in
// user_admin.group_memberships.
type GroupMembership struct {
	// ID is the UUIDv7 primary key of the membership row.
	ID uuid.UUID

	// GroupID references user_admin.groups(id).
	GroupID uuid.GroupID

	// UserID references user_admin.users(id) (strictly PLAYER or GAME_MASTER).
	UserID uuid.UserID

	// MemberRole identifies whether the user participates as PLAYER or GAME_MASTER.
	MemberRole GroupMemberRole

	// SelectedCharacterID is the optional logical UUIDv7 of the single owned Character played in the Group.
	SelectedCharacterID *uuid.CharacterID

	// SelectionLockedAt records when character selection locked upon Group start.
	SelectionLockedAt *time.Time

	// JoinedAt is the UTC timestamp when the user joined the Group.
	JoinedAt time.Time

	// RemovedAt records when the membership ended, if removed.
	RemovedAt *time.Time
}

// GroupInvitation represents a controlled Group invitation row in user_admin.group_invitations.
type GroupInvitation struct {
	// ID is the UUIDv7 primary key of the invitation.
	ID uuid.UUID

	// GroupID references user_admin.groups(id).
	GroupID uuid.GroupID

	// InvitedByUserID references the inviting GAME_MASTER.
	InvitedByUserID uuid.UserID

	// InviteeUserID optionally targets a specific existing user.
	InviteeUserID *uuid.UserID

	// Status tracks the invitation lifecycle state.
	Status InvitationStatus

	// ExpiresAt is the UTC invitation expiration timestamp.
	ExpiresAt time.Time

	// CreatedAt is the UTC creation timestamp.
	CreatedAt time.Time
}

// AuditEntry carries strictly non-PII structural accountability data to be
// sanitized, AEAD-sealed via libs/crypto, and appended to user_admin.audit_logs
// (ADR-0010, ADR-0024, ADR-0025).
type AuditEntry struct {
	// ID optionally supplies a pre-generated UUIDv7; if nil, a fresh UUIDv7 is allocated.
	ID uuid.UUID

	// ActorUserID identifies the acting user UUIDv7 (nil for system/internal bootstrap jobs).
	ActorUserID *uuid.UserID

	// ActorRole records the acting user's role if authenticated.
	ActorRole *Role

	// Action is the canonical uppercase audit event name (for example, "USER_ROLE_UPDATED").
	Action string

	// TargetType identifies the mutated domain entity (for example, "user", "group", "gdpr_request").
	TargetType string

	// TargetID optionally identifies the mutated target UUIDv7.
	TargetID *uuid.UUID

	// GroupID optionally scopes the audit event to a campaign Group.
	GroupID *uuid.GroupID

	// CorrelationID links the audit record to the end-to-end request trace (mandatory non-nil UUIDv7).
	CorrelationID uuid.CorrelationID

	// ServiceVersion overrides the default producing SemVer when non-empty.
	ServiceVersion string

	// OldState holds strictly non-PII pre-mutation structural attributes (nil on inserts).
	OldState map[string]any

	// NewState holds strictly non-PII post-mutation structural attributes (nil on deletes).
	NewState map[string]any

	// Metadata holds strictly non-PII structured operational metadata (never raw emails, names, IPs, or secrets).
	Metadata map[string]any
}

// Validate checks required structural fields on an [AuditEntry] prior to
// zero-PII sanitization and encryption.
func (e AuditEntry) Validate() error {
	if strings.TrimSpace(e.Action) == "" {
		return fmt.Errorf("%w: audit action must not be empty", ErrInvalidArgument)
	}
	if strings.TrimSpace(e.TargetType) == "" {
		return fmt.Errorf("%w: audit target_type must not be empty", ErrInvalidArgument)
	}
	if e.CorrelationID.IsNil() {
		return fmt.Errorf("%w: audit correlation_id must not be nil", ErrInvalidArgument)
	}
	if e.ActorRole != nil && !e.ActorRole.IsValid() {
		return fmt.Errorf("%w: invalid audit actor_role %q", ErrInvalidArgument, *e.ActorRole)
	}
	return nil
}

// OutboxEvent represents a transactional domain event persisted in
// user_admin.outbox_events (with payload_enc sealed via ppenc1 AEAD) before
// reliable relay onto NATS JetStream stream USERS_GOVERNANCE (ADR-0005, ADR-0024).
type OutboxEvent struct {
	// ID is the RFC 9562 UUIDv7 identifier used for row-bound AAD and NATS Nats-Msg-Id deduplication.
	ID uuid.UUID

	// Subject is the canonical USERS_GOVERNANCE subject (for example, "user.registered" or "group.started").
	Subject string

	// Payload holds the serialized non-PII Protobuf princesspink.common.v1.EventEnvelope bytes.
	Payload []byte

	// Headers carries non-PII propagation headers (W3C traceparent/tracestate/baggage and X-Correlation-ID).
	Headers map[string]string

	// CreatedAt is the UTC timestamp when the event was persisted.
	CreatedAt time.Time

	// PublishedAt is the UTC timestamp when JetStream acknowledged publication.
	PublishedAt *time.Time
}

// Validate checks required fields on an [OutboxEvent] before sealing and persistence.
func (e OutboxEvent) Validate() error {
	trimmed := strings.TrimSpace(e.Subject)
	if trimmed == "" || strings.ContainsAny(trimmed, " \t\r\n") {
		return fmt.Errorf("%w: outbox subject %q must be a non-empty NATS subject", ErrInvalidArgument, e.Subject)
	}
	if len(e.Payload) == 0 {
		return fmt.Errorf("%w: outbox payload must not be empty", ErrInvalidArgument)
	}
	return nil
}
