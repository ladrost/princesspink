// SPDX-License-Identifier: BSD-3-Clause

package domain

import (
	"fmt"
	"strings"
)

// Role enumerates the four mutually exclusive platform RBAC roles enforced by
// user-admin (ADR-0010, ADR-0015). SYSTEM_ADMIN obeys hard single-role
// exclusivity and may never transition into or out of any other role.
type Role string

const (
	// RolePlayer represents a standard RPG participant owning characters and joining Groups.
	RolePlayer Role = "PLAYER"

	// RoleGameMaster represents a peer-promoted or initially nominated campaign Game Master.
	RoleGameMaster Role = "GAME_MASTER"

	// RoleSystemAdmin represents an exclusive setup-provisioned platform administrator.
	RoleSystemAdmin Role = "SYSTEM_ADMIN"

	// RoleScientist represents a strictly read-only, non-PII biology researcher.
	RoleScientist Role = "SCIENTIST"
)

// IsValid reports whether r is one of the four defined platform roles.
func (r Role) IsValid() bool {
	switch r {
	case RolePlayer, RoleGameMaster, RoleSystemAdmin, RoleScientist:
		return true
	default:
		return false
	}
}

// String returns the canonical uppercase SQL/audit identifier for r.
func (r Role) String() string {
	return string(r)
}

// CanRegisterPublicly reports whether r may be selected via public /auth/sign-up
// (strictly PLAYER or SCIENTIST per ADR-0010 and ADR-0015).
func (r Role) CanRegisterPublicly() bool {
	return r == RolePlayer || r == RoleScientist
}

// CanJoinGroups reports whether accounts with role r are allowed in
// user_admin.group_memberships (strictly PLAYER or GAME_MASTER).
func (r Role) CanJoinGroups() bool {
	return r == RolePlayer || r == RoleGameMaster
}

// ParseRole parses and normalizes a raw role string.
func ParseRole(raw string) (Role, error) {
	r := Role(strings.ToUpper(strings.TrimSpace(raw)))
	if !r.IsValid() {
		return "", fmt.Errorf("%w: invalid role %q", ErrInvalidArgument, raw)
	}
	return r, nil
}

// ValidateRoleTransition enforces ADR-0010 role transition laws, including hard
// single-role exclusivity for SYSTEM_ADMIN and read-only isolation for SCIENTIST.
func ValidateRoleTransition(from, to Role) error {
	if !from.IsValid() || !to.IsValid() {
		return fmt.Errorf("%w: role transition %q -> %q", ErrInvalidArgument, from, to)
	}
	if from == to {
		return nil
	}
	if from == RoleSystemAdmin || to == RoleSystemAdmin {
		return fmt.Errorf("%w: %s -> %s", ErrSystemAdminRoleImmutable, from, to)
	}
	if from == RoleScientist || to == RoleScientist {
		return fmt.Errorf("%w: SCIENTIST role cannot transition (%s -> %s)", ErrInvalidTransition, from, to)
	}
	return nil
}

// AccountStatus enumerates the lifecycle states stored in user_admin.users.status
// (ADR-0010, ADR-0025).
type AccountStatus string

const (
	// AccountStatusActive indicates a verified, active account allowed full access.
	AccountStatusActive AccountStatus = "ACTIVE"

	// AccountStatusPendingVerification indicates an account awaiting email verification.
	AccountStatusPendingVerification AccountStatus = "PENDING_VERIFICATION"

	// AccountStatusSuspended indicates a temporarily suspended account.
	AccountStatusSuspended AccountStatus = "SUSPENDED"

	// AccountStatusLocked indicates an account temporarily locked due to failed logins.
	AccountStatusLocked AccountStatus = "LOCKED"

	// AccountStatusBanned indicates a SYSTEM_ADMIN-banned account barred from login.
	AccountStatusBanned AccountStatus = "BANNED"

	// AccountStatusRestricted indicates an account under GDPR Art. 18 processing
	// restriction confined strictly to PRIVACY_ONLY sessions (ADR-0025).
	AccountStatusRestricted AccountStatus = "RESTRICTED"

	// AccountStatusErasurePending indicates an account scheduled for irreversible
	// GDPR Art. 17 erasure inside its grace period (ADR-0025).
	AccountStatusErasurePending AccountStatus = "ERASURE_PENDING"

	// AccountStatusDeleted indicates a permanently erased GDPR tombstone account.
	AccountStatusDeleted AccountStatus = "DELETED"
)

// IsValid reports whether s is a defined [AccountStatus].
func (s AccountStatus) IsValid() bool {
	switch s {
	case AccountStatusActive,
		AccountStatusPendingVerification,
		AccountStatusSuspended,
		AccountStatusLocked,
		AccountStatusBanned,
		AccountStatusRestricted,
		AccountStatusErasurePending,
		AccountStatusDeleted:
		return true
	default:
		return false
	}
}

// String returns the canonical uppercase SQL/audit identifier for s.
func (s AccountStatus) String() string {
	return string(s)
}

// RequiresPrivacyOnlyScope reports whether s restricts authenticated sessions
// strictly to GDPR privacy self-service endpoints without waking Eco Modus tiers.
func (s AccountStatus) RequiresPrivacyOnlyScope() bool {
	return s == AccountStatusRestricted || s == AccountStatusErasurePending
}

// ParseAccountStatus parses and normalizes a raw account status string.
func ParseAccountStatus(raw string) (AccountStatus, error) {
	s := AccountStatus(strings.ToUpper(strings.TrimSpace(raw)))
	if !s.IsValid() {
		return "", fmt.Errorf("%w: invalid account status %q", ErrInvalidArgument, raw)
	}
	return s, nil
}

// SessionScope distinguishes full sessions from first-login SYSTEM_ADMIN
// onboarding sessions (ADR-0017) and GDPR privacy-only sessions (ADR-0025).
type SessionScope string

const (
	// SessionScopeFull grants normal RBAC-governed access for the user's role.
	SessionScopeFull SessionScope = "FULL"

	// SessionScopeBootstrapOnboardingOnly confines freshly bootstrapped
	// SYSTEM_ADMIN accounts strictly to password rotation and MFA enrollment.
	SessionScopeBootstrapOnboardingOnly SessionScope = "BOOTSTRAP_ONBOARDING_ONLY"

	// SessionScopePrivacyOnly confines RESTRICTED and ERASURE_PENDING accounts
	// strictly to /account/privacy* GDPR self-service operations.
	SessionScopePrivacyOnly SessionScope = "PRIVACY_ONLY"
)

// IsValid reports whether s is a defined [SessionScope].
func (s SessionScope) IsValid() bool {
	switch s {
	case SessionScopeFull, SessionScopeBootstrapOnboardingOnly, SessionScopePrivacyOnly:
		return true
	default:
		return false
	}
}

// String returns the canonical uppercase SQL/audit identifier for s.
func (s SessionScope) String() string {
	return string(s)
}

// ParseSessionScope parses and normalizes a raw session scope string.
func ParseSessionScope(raw string) (SessionScope, error) {
	s := SessionScope(strings.ToUpper(strings.TrimSpace(raw)))
	if !s.IsValid() {
		return "", fmt.Errorf("%w: invalid session scope %q", ErrInvalidArgument, raw)
	}
	return s, nil
}

// GroupStatus enumerates the lifecycle states stored in user_admin.groups.status.
type GroupStatus string

const (
	// GroupStatusLobby indicates a Group open for invitations and character selection.
	GroupStatusLobby GroupStatus = "LOBBY"

	// GroupStatusActive indicates a started Group with a locked sim_start_date.
	GroupStatusActive GroupStatus = "ACTIVE"

	// GroupStatusPausedNoGM indicates a Group paused after its managing GM was revoked or banned.
	GroupStatusPausedNoGM GroupStatus = "PAUSED_NO_GM"

	// GroupStatusArchived indicates a permanently ended Group.
	GroupStatusArchived GroupStatus = "ARCHIVED"
)

// IsValid reports whether s is a defined [GroupStatus].
func (s GroupStatus) IsValid() bool {
	switch s {
	case GroupStatusLobby, GroupStatusActive, GroupStatusPausedNoGM, GroupStatusArchived:
		return true
	default:
		return false
	}
}

// String returns the canonical uppercase SQL/audit identifier for s.
func (s GroupStatus) String() string {
	return string(s)
}

// ParseGroupStatus parses and normalizes a raw Group status string.
func ParseGroupStatus(raw string) (GroupStatus, error) {
	s := GroupStatus(strings.ToUpper(strings.TrimSpace(raw)))
	if !s.IsValid() {
		return "", fmt.Errorf("%w: invalid group status %q", ErrInvalidArgument, raw)
	}
	return s, nil
}

// GroupMemberRole distinguishes a Player participant from a Group's managing Game Master.
type GroupMemberRole string

const (
	// GroupMemberRolePlayer identifies a Player seat inside a Group.
	GroupMemberRolePlayer GroupMemberRole = "PLAYER"

	// GroupMemberRoleGameMaster identifies the managing Game Master inside a Group.
	GroupMemberRoleGameMaster GroupMemberRole = "GAME_MASTER"
)

// IsValid reports whether r is a defined [GroupMemberRole].
func (r GroupMemberRole) IsValid() bool {
	return r == GroupMemberRolePlayer || r == GroupMemberRoleGameMaster
}

// String returns the canonical uppercase SQL/audit identifier for r.
func (r GroupMemberRole) String() string {
	return string(r)
}

// InvitationStatus enumerates the lifecycle states of user_admin.group_invitations.
type InvitationStatus string

const (
	// InvitationStatusPending indicates an open invitation awaiting response.
	InvitationStatusPending InvitationStatus = "PENDING"

	// InvitationStatusAccepted indicates an accepted invitation.
	InvitationStatusAccepted InvitationStatus = "ACCEPTED"

	// InvitationStatusDeclined indicates a declined invitation.
	InvitationStatusDeclined InvitationStatus = "DECLINED"

	// InvitationStatusExpired indicates an invitation past its expires_at deadline.
	InvitationStatusExpired InvitationStatus = "EXPIRED"

	// InvitationStatusRevoked indicates an invitation withdrawn by the managing GM.
	InvitationStatusRevoked InvitationStatus = "REVOKED"
)

// IsValid reports whether s is a defined [InvitationStatus].
func (s InvitationStatus) IsValid() bool {
	switch s {
	case InvitationStatusPending, InvitationStatusAccepted, InvitationStatusDeclined, InvitationStatusExpired, InvitationStatusRevoked:
		return true
	default:
		return false
	}
}

// String returns the canonical uppercase SQL/audit identifier for s.
func (s InvitationStatus) String() string {
	return string(s)
}

// GmPromotionStatus enumerates the lifecycle states of peer GM promotion requests
// stored in user_admin.gm_promotion_requests (ADR-0010).
type GmPromotionStatus string

const (
	// GmPromotionStatusPending indicates an open request awaiting target GM decision.
	GmPromotionStatusPending GmPromotionStatus = "PENDING"

	// GmPromotionStatusApproved indicates the target GM promoted the requester.
	GmPromotionStatusApproved GmPromotionStatus = "APPROVED"

	// GmPromotionStatusRejected indicates the target GM declined the request.
	GmPromotionStatusRejected GmPromotionStatus = "REJECTED"

	// GmPromotionStatusCancelled indicates the requester canceled or system invalidated the request.
	GmPromotionStatusCancelled GmPromotionStatus = "CANCELLED" //nolint:misspell // Matches authoritative SQL CHECK and Protobuf enum literal CANCELLED (ADR-0010).

	// GmPromotionStatusExpired indicates the request passed its expires_at deadline.
	GmPromotionStatusExpired GmPromotionStatus = "EXPIRED"
)

// IsValid reports whether s is a defined [GmPromotionStatus].
func (s GmPromotionStatus) IsValid() bool {
	switch s {
	case GmPromotionStatusPending,
		GmPromotionStatusApproved,
		GmPromotionStatusRejected,
		GmPromotionStatusCancelled,
		GmPromotionStatusExpired:
		return true
	default:
		return false
	}
}

// String returns the canonical uppercase SQL/audit identifier for s.
func (s GmPromotionStatus) String() string {
	return string(s)
}

// ParseGmPromotionStatus parses and normalizes a raw GM promotion status string.
func ParseGmPromotionStatus(raw string) (GmPromotionStatus, error) {
	s := GmPromotionStatus(strings.ToUpper(strings.TrimSpace(raw)))
	if !s.IsValid() {
		return "", fmt.Errorf("%w: invalid gm promotion status %q", ErrInvalidArgument, raw)
	}
	return s, nil
}

// ConsentPurpose enumerates the closed set of GDPR consent and notice purposes
// recorded immutably in user_admin.user_consents (ADR-0025).
type ConsentPurpose string

const (
	// ConsentPurposePrivacyNoticeAcknowledged records Art. 13/14 Privacy Policy acknowledgment.
	ConsentPurposePrivacyNoticeAcknowledged ConsentPurpose = "PRIVACY_NOTICE_ACKNOWLEDGED"

	// ConsentPurposeAgeThresholdAttested records Art. 8 boolean minimum-age attestation.
	ConsentPurposeAgeThresholdAttested ConsentPurpose = "AGE_THRESHOLD_ATTESTED"

	// ConsentPurposeOptionalCommunityDisplay records unbundled Art. 6(1)(a) community attribution consent.
	ConsentPurposeOptionalCommunityDisplay ConsentPurpose = "OPTIONAL_COMMUNITY_DISPLAY"

	// ConsentPurposeOptionalProductCommunications records unbundled Art. 6(1)(a) product notice consent.
	ConsentPurposeOptionalProductCommunications ConsentPurpose = "OPTIONAL_PRODUCT_COMMUNICATIONS"
)

// IsValid reports whether p is a defined [ConsentPurpose].
func (p ConsentPurpose) IsValid() bool {
	switch p {
	case ConsentPurposePrivacyNoticeAcknowledged,
		ConsentPurposeAgeThresholdAttested,
		ConsentPurposeOptionalCommunityDisplay,
		ConsentPurposeOptionalProductCommunications:
		return true
	default:
		return false
	}
}

// String returns the canonical uppercase SQL/audit identifier for p.
func (p ConsentPurpose) String() string {
	return string(p)
}

// IsOptionalArt6a reports whether p is an unbundled optional GDPR Art. 6(1)(a)
// consent purpose that defaults to false at SignUp (ADR-0025).
func (p ConsentPurpose) IsOptionalArt6a() bool {
	return p == ConsentPurposeOptionalCommunityDisplay || p == ConsentPurposeOptionalProductCommunications
}

// ParseConsentPurpose parses and normalizes a raw GDPR consent purpose string.
func ParseConsentPurpose(raw string) (ConsentPurpose, error) {
	p := ConsentPurpose(strings.ToUpper(strings.TrimSpace(raw)))
	if !p.IsValid() {
		return "", fmt.Errorf("%w: invalid consent purpose %q", ErrInvalidArgument, raw)
	}
	return p, nil
}

// ConsentSource identifies the channel through which a user_admin.user_consents
// entry was captured (ADR-0025).
type ConsentSource string

const (
	// ConsentSourceSignUp indicates consent captured during public /auth/sign-up.
	ConsentSourceSignUp ConsentSource = "SIGN_UP"

	// ConsentSourceAccountPrivacyUI indicates consent updated on /account/privacy.
	ConsentSourceAccountPrivacyUI ConsentSource = "ACCOUNT_PRIVACY_UI"

	// ConsentSourceAPI indicates consent updated via /api/v1/users/me/privacy/*.
	ConsentSourceAPI ConsentSource = "API"

	// ConsentSourceAdminRecorded indicates consent recorded during an offline admin DSR.
	ConsentSourceAdminRecorded ConsentSource = "ADMIN_RECORDED"
)

// IsValid reports whether s is a defined [ConsentSource].
func (s ConsentSource) IsValid() bool {
	switch s {
	case ConsentSourceSignUp, ConsentSourceAccountPrivacyUI, ConsentSourceAPI, ConsentSourceAdminRecorded:
		return true
	default:
		return false
	}
}

// String returns the canonical uppercase SQL/audit identifier for s.
func (s ConsentSource) String() string {
	return string(s)
}

// GdprRequestType classifies statutory GDPR Chapter III Data-Subject Requests
// stored in user_admin.gdpr_requests (ADR-0025).
type GdprRequestType string

const (
	// GdprRequestTypeAccessExport represents an Art. 15 Access / Art. 20 Portability export.
	GdprRequestTypeAccessExport GdprRequestType = "ACCESS_EXPORT"

	// GdprRequestTypeRectification represents an Art. 16 contested-record rectification review.
	GdprRequestTypeRectification GdprRequestType = "RECTIFICATION"

	// GdprRequestTypeErasure represents an Art. 17 Right to Erasure request.
	GdprRequestTypeErasure GdprRequestType = "ERASURE"

	// GdprRequestTypeRestriction represents an Art. 18 Restriction of Processing request.
	GdprRequestTypeRestriction GdprRequestType = "RESTRICTION"

	// GdprRequestTypeObjection represents an Art. 21 Right to Object request.
	GdprRequestTypeObjection GdprRequestType = "OBJECTION"
)

// IsValid reports whether t is a defined [GdprRequestType].
func (t GdprRequestType) IsValid() bool {
	switch t {
	case GdprRequestTypeAccessExport,
		GdprRequestTypeRectification,
		GdprRequestTypeErasure,
		GdprRequestTypeRestriction,
		GdprRequestTypeObjection:
		return true
	default:
		return false
	}
}

// String returns the canonical uppercase SQL/audit identifier for t.
func (t GdprRequestType) String() string {
	return string(t)
}

// ParseGdprRequestType parses and normalizes a raw GDPR request type string.
func ParseGdprRequestType(raw string) (GdprRequestType, error) {
	t := GdprRequestType(strings.ToUpper(strings.TrimSpace(raw)))
	if !t.IsValid() {
		return "", fmt.Errorf("%w: invalid gdpr request type %q", ErrInvalidArgument, raw)
	}
	return t, nil
}

// GdprRequestStatus enumerates the lifecycle states stored in
// user_admin.gdpr_requests.status (ADR-0025).
type GdprRequestStatus string

const (
	// GdprRequestStatusPending indicates an open DSR awaiting processing.
	GdprRequestStatusPending GdprRequestStatus = "PENDING"

	// GdprRequestStatusInProgress indicates a DSR actively being processed.
	GdprRequestStatusInProgress GdprRequestStatus = "IN_PROGRESS"

	// GdprRequestStatusGracePeriod indicates a scheduled erasure awaiting execute_after.
	GdprRequestStatusGracePeriod GdprRequestStatus = "GRACE_PERIOD"

	// GdprRequestStatusCompleted indicates a fulfilled DSR.
	GdprRequestStatusCompleted GdprRequestStatus = "COMPLETED"

	// GdprRequestStatusRejected indicates a DSR declined with statutory grounds.
	GdprRequestStatusRejected GdprRequestStatus = "REJECTED"

	// GdprRequestStatusCancelled indicates a DSR withdrawn prior to completion.
	GdprRequestStatusCancelled GdprRequestStatus = "CANCELLED" //nolint:misspell // Matches authoritative SQL CHECK and Protobuf enum literal CANCELLED (ADR-0025).

	// GdprRequestStatusPartiallyRetainedLegalHold indicates PII was erased while a
	// bounded-TTL Art. 17(3)(e) legal hold remains.
	GdprRequestStatusPartiallyRetainedLegalHold GdprRequestStatus = "PARTIALLY_RETAINED_LEGAL_HOLD"
)

// IsValid reports whether s is a defined [GdprRequestStatus].
func (s GdprRequestStatus) IsValid() bool {
	switch s {
	case GdprRequestStatusPending,
		GdprRequestStatusInProgress,
		GdprRequestStatusGracePeriod,
		GdprRequestStatusCompleted,
		GdprRequestStatusRejected,
		GdprRequestStatusCancelled,
		GdprRequestStatusPartiallyRetainedLegalHold:
		return true
	default:
		return false
	}
}

// String returns the canonical uppercase SQL/audit identifier for s.
func (s GdprRequestStatus) String() string {
	return string(s)
}

// IsOpen reports whether s represents a non-terminal DSR state occupying a
// per-(user_id, request_type) active slot (PENDING, IN_PROGRESS, or GRACE_PERIOD).
func (s GdprRequestStatus) IsOpen() bool {
	return s == GdprRequestStatusPending || s == GdprRequestStatusInProgress || s == GdprRequestStatusGracePeriod
}

// ParseGdprRequestStatus parses and normalizes a raw GDPR request status string.
func ParseGdprRequestStatus(raw string) (GdprRequestStatus, error) {
	s := GdprRequestStatus(strings.ToUpper(strings.TrimSpace(raw)))
	if !s.IsValid() {
		return "", fmt.Errorf("%w: invalid gdpr request status %q", ErrInvalidArgument, raw)
	}
	return s, nil
}

// LegalHoldBasis identifies the statutory GDPR Art. 17(3) exception justifying
// bounded retention or refusal (ADR-0025).
type LegalHoldBasis string

const (
	// LegalHoldBasisArt173BLegalObligation corresponds to Art. 17(3)(b).
	LegalHoldBasisArt173BLegalObligation LegalHoldBasis = "ART_17_3_B_LEGAL_OBLIGATION"

	// LegalHoldBasisArt173EAbusePrevention corresponds to Art. 17(3)(e) abuse prevention.
	LegalHoldBasisArt173EAbusePrevention LegalHoldBasis = "ART_17_3_E_ABUSE_PREVENTION"

	// LegalHoldBasisArt173ELegalClaims corresponds to Art. 17(3)(e) legal claims.
	LegalHoldBasisArt173ELegalClaims LegalHoldBasis = "ART_17_3_E_LEGAL_CLAIMS"
)

// IsValid reports whether b is a defined [LegalHoldBasis].
func (b LegalHoldBasis) IsValid() bool {
	switch b {
	case LegalHoldBasisArt173BLegalObligation, LegalHoldBasisArt173EAbusePrevention, LegalHoldBasisArt173ELegalClaims:
		return true
	default:
		return false
	}
}

// String returns the canonical uppercase SQL/audit identifier for b.
func (b LegalHoldBasis) String() string {
	return string(b)
}

// ErasureKeyStatus identifies the lifecycle state of a per-user crypto-shredding
// DEK in user_admin.user_erasure_keys (ADR-0025).
type ErasureKeyStatus string

const (
	// ErasureKeyStatusActive marks an active wrapped per-user PII DEK.
	ErasureKeyStatusActive ErasureKeyStatus = "ACTIVE"

	// ErasureKeyStatusShredded marks an irreversibly shredded per-user PII DEK.
	ErasureKeyStatusShredded ErasureKeyStatus = "SHREDDED"
)

// IsValid reports whether s is a defined [ErasureKeyStatus].
func (s ErasureKeyStatus) IsValid() bool {
	return s == ErasureKeyStatusActive || s == ErasureKeyStatusShredded
}

// String returns the canonical uppercase SQL/audit identifier for s.
func (s ErasureKeyStatus) String() string {
	return string(s)
}

// GdprRecipientAckStatus tracks downstream microservice Art. 19 acknowledgment
// status in user_admin.gdpr_recipient_acknowledgments (ADR-0025).
type GdprRecipientAckStatus string

const (
	// GdprRecipientAckStatusPending indicates awaiting downstream acknowledgment.
	GdprRecipientAckStatusPending GdprRecipientAckStatus = "PENDING"

	// GdprRecipientAckStatusAcknowledged indicates confirmed downstream fulfillment.
	GdprRecipientAckStatusAcknowledged GdprRecipientAckStatus = "ACKNOWLEDGED"

	// GdprRecipientAckStatusFailed indicates downstream processing reported an error.
	GdprRecipientAckStatusFailed GdprRecipientAckStatus = "FAILED"
)

// IsValid reports whether s is a defined [GdprRecipientAckStatus].
func (s GdprRecipientAckStatus) IsValid() bool {
	switch s {
	case GdprRecipientAckStatusPending, GdprRecipientAckStatusAcknowledged, GdprRecipientAckStatusFailed:
		return true
	default:
		return false
	}
}

// String returns the canonical uppercase SQL/audit identifier for s.
func (s GdprRecipientAckStatus) String() string {
	return string(s)
}

// ProcessingRestrictionGround enumerates the statutory GDPR Art. 18(1) bases
// for restricting processing of an account (ADR-0025).
type ProcessingRestrictionGround string

const (
	// ProcessingRestrictionGroundAccuracyContested corresponds to Art. 18(1)(a).
	ProcessingRestrictionGroundAccuracyContested ProcessingRestrictionGround = "ACCURACY_CONTESTED"

	// ProcessingRestrictionGroundUnlawfulProcessingOpposedErasure corresponds to Art. 18(1)(b).
	ProcessingRestrictionGroundUnlawfulProcessingOpposedErasure ProcessingRestrictionGround = "UNLAWFUL_PROCESSING_OPPOSED_ERASURE"

	// ProcessingRestrictionGroundLegalClaimsRetention corresponds to Art. 18(1)(c).
	ProcessingRestrictionGroundLegalClaimsRetention ProcessingRestrictionGround = "LEGAL_CLAIMS_RETENTION"

	// ProcessingRestrictionGroundPendingObjectionVerification corresponds to Art. 18(1)(d).
	ProcessingRestrictionGroundPendingObjectionVerification ProcessingRestrictionGround = "PENDING_OBJECTION_VERIFICATION"
)

// IsValid reports whether g is a defined [ProcessingRestrictionGround].
func (g ProcessingRestrictionGround) IsValid() bool {
	switch g {
	case ProcessingRestrictionGroundAccuracyContested,
		ProcessingRestrictionGroundUnlawfulProcessingOpposedErasure,
		ProcessingRestrictionGroundLegalClaimsRetention,
		ProcessingRestrictionGroundPendingObjectionVerification:
		return true
	default:
		return false
	}
}

// String returns the canonical uppercase SQL/audit identifier for g.
func (g ProcessingRestrictionGround) String() string {
	return string(g)
}

// ObjectionScope enumerates the Art. 6(1)(f) legitimate-interest processing
// categories subject to a data subject's Art. 21 Right to Object (ADR-0025).
type ObjectionScope string

const (
	// ObjectionScopeSessionSecurityMetadata covers truncated IP / user-agent security telemetry.
	ObjectionScopeSessionSecurityMetadata ObjectionScope = "SESSION_SECURITY_METADATA"

	// ObjectionScopeCommunityAlmanacAttribution covers optional community attribution display.
	ObjectionScopeCommunityAlmanacAttribution ObjectionScope = "COMMUNITY_ALMANAC_ATTRIBUTION"

	// ObjectionScopeGovernanceAuditInterest covers non-PII governance/anti-abuse accountability records.
	ObjectionScopeGovernanceAuditInterest ObjectionScope = "GOVERNANCE_AUDIT_INTEREST"
)

// IsValid reports whether o is a defined [ObjectionScope].
func (o ObjectionScope) IsValid() bool {
	switch o {
	case ObjectionScopeSessionSecurityMetadata,
		ObjectionScopeCommunityAlmanacAttribution,
		ObjectionScopeGovernanceAuditInterest:
		return true
	default:
		return false
	}
}

// String returns the canonical uppercase SQL/audit identifier for o.
func (o ObjectionScope) String() string {
	return string(o)
}

// MFAMethod enumerates multi-factor authentication credential types persisted
// in user_admin.mfa_credentials (ADR-0010).
type MFAMethod string

const (
	// MFAMethodTOTP identifies RFC 6238 time-based one-time passwords.
	MFAMethodTOTP MFAMethod = "TOTP"

	// MFAMethodWebAuthn identifies WebAuthn / Passkey authenticators.
	MFAMethodWebAuthn MFAMethod = "WEBAUTHN"
)

// IsValid reports whether m is a defined [MFAMethod].
func (m MFAMethod) IsValid() bool {
	return m == MFAMethodTOTP || m == MFAMethodWebAuthn
}

// String returns the canonical uppercase SQL/audit identifier for m.
func (m MFAMethod) String() string {
	return string(m)
}
