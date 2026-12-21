// SPDX-License-Identifier: BSD-3-Clause

package service

import (
	"context"
	"crypto/sha512"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sort"
	"strings"
	"time"

	"golang.org/x/sync/errgroup"
	"google.golang.org/protobuf/types/known/timestamppb"

	sharedcfg "github.com/ladrost/princesspink/libs/config"
	commonv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/common/v1"
	useradminv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/useradmin/v1"
	"github.com/ladrost/princesspink/libs/uuid"
	svccfg "github.com/ladrost/princesspink/services/user-admin/internal/config"
	uacrypto "github.com/ladrost/princesspink/services/user-admin/internal/crypto"
	"github.com/ladrost/princesspink/services/user-admin/internal/domain"
	"github.com/ladrost/princesspink/services/user-admin/internal/repository"
)

const (
	gdprExportFormatJSONV1           = "JSON_V1"
	gdprExportSchemaVersionV1        = "princesspink.gdpr.export.v1"
	gdprRequestDueDuration           = 30 * 24 * time.Hour
	gdprMaxExtendedDuration          = 90 * 24 * time.Hour
	defaultExportCollectorTimeout    = 10 * time.Second
	defaultExportCollectorMaxWorkers = 4
)

// CanonicalGdprRecipientServices lists every downstream bounded context tracked
// in user_admin.gdpr_recipient_acknowledgments for GDPR Art. 19 notification
// fulfillment (ADR-0025).
var CanonicalGdprRecipientServices = []string{
	"character-registry",
	"chat-service",
	"gamification-service",
	"stats-aggregator",
	"website-service",
}

func isCanonicalGdprRecipientService(name string) bool {
	return slices.Contains(CanonicalGdprRecipientServices, name)
}

// ListConsentsInput carries parameters for [GdprService.ListConsents].
type ListConsentsInput struct {
	// Actor identifies the authenticated caller.
	Actor Actor

	// TargetUserID optionally targets another user when invoked by an MFA-verified
	// ACTIVE SYSTEM_ADMIN in FULL scope.
	TargetUserID *uuid.UserID
}

// ListConsentsOutput returns effective consent states (latest row per purpose)
// alongside the complete append-only consent ledger (newest first).
type ListConsentsOutput struct {
	// EffectiveConsents holds at most one latest record per ConsentPurpose.
	EffectiveConsents []domain.UserConsent

	// History holds the complete append-only consent history ordered newest first.
	History []domain.UserConsent

	// ServiceVersion is the embedded user-admin SemVer string.
	ServiceVersion string
}

// UpdateConsentInput carries parameters for [GdprService.UpdateConsent].
type UpdateConsentInput struct {
	// Actor identifies the authenticated data subject.
	Actor Actor

	// Purpose identifies the optional Art. 6(1)(a) consent to grant or withdraw.
	Purpose domain.ConsentPurpose

	// Granted specifies the new effective boolean preference.
	Granted bool

	// PolicyVersion optionally overrides the associated /privacy policy revision.
	PolicyVersion string

	// PolicyContentSHA384 optionally supplies the 96-hex-char digest matching PolicyVersion.
	PolicyContentSHA384 string

	// Source identifies the consent capture channel (ACCOUNT_PRIVACY_UI or API; defaults to API).
	Source *domain.ConsentSource
}

// UpdateConsentOutput returns the newly appended immutable consent row and
// updated effective consent list.
type UpdateConsentOutput struct {
	// Consent is the newly appended immutable user_admin.user_consents record.
	Consent domain.UserConsent

	// EffectiveConsents lists the updated effective state per ConsentPurpose.
	EffectiveConsents []domain.UserConsent

	// ServiceVersion is the embedded user-admin SemVer string.
	ServiceVersion string
}

// AcknowledgePrivacyPolicyInput carries parameters for [GdprService.AcknowledgePrivacyPolicy].
type AcknowledgePrivacyPolicyInput struct {
	// Actor identifies the authenticated data subject.
	Actor Actor

	// PolicyVersion identifies the /privacy policy revision being acknowledged.
	PolicyVersion string

	// PolicyContentSHA384 holds the 96-hex-char SHA-384 digest of that policy text.
	PolicyContentSHA384 string

	// Source identifies the capture channel (ACCOUNT_PRIVACY_UI or API; defaults to API).
	Source *domain.ConsentSource
}

// AcknowledgePrivacyPolicyOutput returns the newly appended Privacy Policy
// acknowledgment receipt.
type AcknowledgePrivacyPolicyOutput struct {
	// Consent is the newly appended PRIVACY_NOTICE_ACKNOWLEDGED consent row.
	Consent domain.UserConsent

	// ServiceVersion is the embedded user-admin SemVer string.
	ServiceVersion string
}

// RequestDataExportInput carries parameters for [GdprService.RequestDataExport].
type RequestDataExportInput struct {
	// Actor identifies the authenticated data subject.
	Actor Actor

	// CurrentPassword supplies password re-authentication (optional when a fresh
	// <= 5 min MFA step-up is already present on the session).
	CurrentPassword *string

	// TOTPCode optionally supplies a fresh 6-digit TOTP code when MFA is enabled
	// without a fresh step-up.
	TOTPCode *string
}

// RequestDataExportOutput returns the completed ACCESS_EXPORT DSR and
// ephemeral encrypted artifact metadata.
type RequestDataExportOutput struct {
	// Request is the persisted GDPR ACCESS_EXPORT request record.
	Request domain.GdprRequest

	// Artifact is the encrypted export artifact metadata (never contains payload bytes).
	Artifact domain.GdprExportArtifact

	// ServiceVersion is the embedded user-admin SemVer string.
	ServiceVersion string
}

// GetDataExportStatusInput carries parameters for [GdprService.GetDataExportStatus].
type GetDataExportStatusInput struct {
	// Actor identifies the authenticated caller (data subject or MFA-verified SYSTEM_ADMIN).
	Actor Actor

	// RequestID identifies the ACCESS_EXPORT DSR.
	RequestID uuid.UUID
}

// GetDataExportStatusOutput returns DSR workflow state and export metadata.
type GetDataExportStatusOutput struct {
	// Request holds the ACCESS_EXPORT DSR details.
	Request domain.GdprRequest

	// Artifact optionally holds the associated export artifact metadata when generated.
	Artifact *domain.GdprExportArtifact

	// EvaluatedAt is the UTC evaluation timestamp used to assess export availability.
	EvaluatedAt time.Time

	// ServiceVersion is the embedded user-admin SemVer string.
	ServiceVersion string
}

// DownloadDataExportInput carries parameters for [GdprService.DownloadDataExport].
type DownloadDataExportInput struct {
	// Actor identifies the authenticated data subject owning the export.
	Actor Actor

	// RequestID identifies the ACCESS_EXPORT DSR whose bundle is downloaded.
	RequestID uuid.UUID
}

// DownloadDataExportOutput returns the decrypted portable UTF-8 JSON export
// payload and verified integrity digest.
type DownloadDataExportOutput struct {
	// Artifact holds the updated export artifact metadata with DownloadedAt stamped.
	Artifact domain.GdprExportArtifact

	// PayloadJSON holds the verified UTF-8 JSON bundle (princesspink.gdpr.export.v1).
	PayloadJSON []byte

	// ServiceVersion is the embedded user-admin SemVer string.
	ServiceVersion string
}

// GdprServiceDeps bundles dependencies required to construct [GdprService].
type GdprServiceDeps struct {
	// Config holds validated user-admin runtime settings including GDPR retention/cooldown bounds.
	Config svccfg.Config

	// ServiceVersion is the embedded user-admin SemVer string.
	ServiceVersion string

	// ReadDB is an optional non-transactional DBTX (such as *pgxpool.Pool).
	ReadDB repository.DBTX

	// Transactor coordinates atomic PostgreSQL 19+ transactions.
	Transactor Transactor

	// Users reads and locks user_admin.users rows.
	Users GdprUserStore

	// ErasureKeys loads per-user ML-KEM-1024-wrapped PII DEKs.
	ErasureKeys UserErasureKeyTxStore

	// Consents reads and appends immutable user_admin.user_consents rows.
	Consents ConsentStore

	// Sessions loads active sessions for re-authentication and step-up checks.
	Sessions GdprSessionStore

	// MFA verifies optional TOTP re-authentication codes.
	MFA GdprMFAStore

	// Gdpr manages gdpr_requests, gdpr_export_artifacts, and sanitized snapshots.
	Gdpr GdprStore

	// Tokens hard-deletes verification, password-reset, and email-change tokens on erasure.
	Tokens GdprTokenStore

	// Groups pauses GM-managed Groups (PAUSED_NO_GM) and cancels open invitations.
	Groups GdprGroupStore

	// Governance cancels open promotion requests and manages bounded Art. 17(3)(e) ban holds.
	Governance GdprGovernanceStore

	// Audit records zero-PII encrypted accountability logs.
	Audit AuditWriter

	// Outbox enqueues encrypted USERS_GOVERNANCE events.
	Outbox OutboxEnqueuer

	// Presence optionally updates bounded Eco Modus active-session gauges.
	Presence PresenceRecorder

	// SLAMetrics optionally records low-cardinality GDPR DSR SLA Prometheus metrics.
	SLAMetrics GdprSLAMetricsRecorder

	// Passwords verifies current passwords and seals irreversible password tombstones.
	Passwords PasswordHasher

	// TOTP verifies RFC 6238 codes during export and erasure re-authentication.
	TOTP *uacrypto.TOTPEngine

	// ErasureKeyManager seals and opens per-user PII fields and export bundles.
	ErasureKeyManager *uacrypto.UserErasureKeyManager

	// ExportCollectors optionally supplies Phase 2/4 federated context collectors.
	ExportCollectors []UserDataExportCollector

	// Logger emits non-PII structured logs via libs/logging.
	Logger *slog.Logger

	// Now overrides the UTC wall clock for deterministic testing.
	Now func() time.Time
}

// GdprService implements European GDPR (Regulation (EU) 2016/679) Chapter III
// Data-Subject Rights (Art. 7 consents, Art. 15/20 exports, Art. 16 contested
// reviews, Art. 17 cryptographic erasure, Art. 18 restriction, Art. 19
// recipient acks, Art. 21 objections) and SYSTEM_ADMIN oversight inside
// services/user-admin (ADR-0024, ADR-0025).
type GdprService struct {
	cfg              svccfg.Config
	version          string
	readDB           repository.DBTX
	tx               Transactor
	users            GdprUserStore
	erasureKeys      UserErasureKeyTxStore
	consents         ConsentStore
	sessions         GdprSessionStore
	mfa              GdprMFAStore
	tokens           GdprTokenStore
	groups           GdprGroupStore
	governance       GdprGovernanceStore
	gdpr             GdprStore
	audit            AuditWriter
	outbox           OutboxEnqueuer
	presence         PresenceRecorder
	slaMetrics       GdprSLAMetricsRecorder
	passwords        PasswordHasher
	totp             *uacrypto.TOTPEngine
	erasureKeyMgr    *uacrypto.UserErasureKeyManager
	exportCollectors []UserDataExportCollector
	logger           *slog.Logger
	nowFn            func() time.Time
}

// NewGdprService validates dependencies and constructs a [GdprService].
func NewGdprService(deps GdprServiceDeps) (*GdprService, error) {
	if deps.Transactor == nil || deps.Users == nil || deps.ErasureKeys == nil ||
		deps.Consents == nil || deps.Sessions == nil || deps.MFA == nil ||
		deps.Gdpr == nil || deps.Audit == nil {
		return nil, fmt.Errorf("%w: GdprService requires core persistence and audit dependencies", domain.ErrInvalidArgument)
	}
	if deps.Passwords == nil || deps.TOTP == nil || deps.ErasureKeyManager == nil {
		return nil, fmt.Errorf("%w: GdprService requires cryptography engine dependencies", domain.ErrInvalidArgument)
	}

	_, logger, nowFn, version := resolveServiceDefaults(nil, deps.Logger, deps.Now, deps.ServiceVersion)

	collectors := make([]UserDataExportCollector, 0, len(deps.ExportCollectors))
	seenContexts := map[string]struct{}{"user_admin": {}}
	for _, c := range deps.ExportCollectors {
		if c == nil {
			continue
		}
		ctxName := strings.TrimSpace(c.ContextName())
		if ctxName == "" {
			return nil, fmt.Errorf("%w: export collector ContextName must not be empty", domain.ErrInvalidArgument)
		}
		if _, dup := seenContexts[ctxName]; dup {
			return nil, fmt.Errorf("%w: duplicate export collector context %q", domain.ErrInvalidArgument, ctxName)
		}
		seenContexts[ctxName] = struct{}{}
		collectors = append(collectors, c)
	}
	sort.Slice(collectors, func(i, j int) bool {
		return collectors[i].ContextName() < collectors[j].ContextName()
	})

	return &GdprService{
		cfg:              deps.Config,
		version:          version,
		readDB:           deps.ReadDB,
		tx:               deps.Transactor,
		users:            deps.Users,
		erasureKeys:      deps.ErasureKeys,
		consents:         deps.Consents,
		sessions:         deps.Sessions,
		mfa:              deps.MFA,
		tokens:           deps.Tokens,
		groups:           deps.Groups,
		governance:       deps.Governance,
		gdpr:             deps.Gdpr,
		audit:            deps.Audit,
		outbox:           deps.Outbox,
		presence:         deps.Presence,
		slaMetrics:       deps.SLAMetrics,
		passwords:        deps.Passwords,
		totp:             deps.TOTP,
		erasureKeyMgr:    deps.ErasureKeyManager,
		exportCollectors: collectors,
		logger:           logger,
		nowFn:            nowFn,
	}, nil
}

func (s *GdprService) now() time.Time {
	return s.nowFn().UTC()
}

func (s *GdprService) exportTTL() time.Duration {
	if s.cfg.GDPR.ExportTTL > 0 {
		return s.cfg.GDPR.ExportTTL
	}
	return 72 * time.Hour
}

func (s *GdprService) presenceTTL() time.Duration {
	if s.cfg.AuthPolicy.SessionPresenceGrace > 0 {
		return s.cfg.AuthPolicy.SessionPresenceGrace
	}
	return 2 * time.Minute
}

func (s *GdprService) banHoldRetentionDuration() time.Duration {
	days := s.cfg.GDPR.BanHoldRetentionDays
	if days <= 0 {
		days = 365
	}
	return time.Duration(days) * 24 * time.Hour
}

func (s *GdprService) allowImmediateLocalDevErasure() bool {
	if s.cfg.GDPR.ErasureGracePeriod != 0 {
		return false
	}
	env := s.cfg.Service.Environment
	return env == "" || env == sharedcfg.EnvironmentLocal || env == sharedcfg.EnvironmentDev
}

func (s *GdprService) recordSLAMetric(ctx context.Context, reqType domain.GdprRequestType, status domain.GdprRequestStatus) {
	if s.slaMetrics == nil {
		return
	}
	s.slaMetrics.RecordRequestTransition(ctx, reqType, status)
	counts, err := s.gdpr.CollectGdprSLAMetrics(ctx, s.readDB, s.now())
	if err != nil {
		s.logger.WarnContext(ctx, "failed to refresh overdue gdpr metric", slog.String("error", err.Error()))
		return
	}
	s.slaMetrics.SetOverdueRequests(ctx, counts.OverdueCount)
}

func (s *GdprService) refreshPresenceBestEffort(ctx context.Context, now time.Time, role domain.Role) {
	if s.presence == nil || !role.IsValid() {
		return
	}
	cnt, err := s.sessions.CountActivePresenceByRole(ctx, s.readDB, role, now.Add(-s.presenceTTL()), now)
	if err != nil {
		s.logger.WarnContext(ctx, "failed to refresh role presence gauge", slog.String("role", role.String()), slog.String("error", err.Error()))
		return
	}
	s.presence.SetActiveSessions(ctx, role, cnt)
}

// ListConsents reads the caller's (or, for MFA-verified ACTIVE SYSTEM_ADMIN in
// FULL scope, a target user's) append-only consent ledger newest-first and
// derives effective state from the latest row per ConsentPurpose (ADR-0025).
func (s *GdprService) ListConsents(ctx context.Context, in ListConsentsInput) (ListConsentsOutput, error) {
	ctx, _ = resolveCorrelationID(ctx, in.Actor.CorrelationID)
	now := s.now()

	actorUser, actorSess, err := s.loadGdprActor(ctx, s.readDB, in.Actor, now)
	if err != nil {
		return ListConsentsOutput{}, err
	}

	targetID := actorUser.ID
	if in.TargetUserID != nil && !in.TargetUserID.IsNil() {
		targetID = *in.TargetUserID
	}

	if targetID != actorUser.ID {
		if adminErr := s.requireAdminFullRead(actorUser, actorSess); adminErr != nil {
			return ListConsentsOutput{}, adminErr
		}
		if _, getErr := s.users.GetUserByID(ctx, s.readDB, targetID); getErr != nil {
			return ListConsentsOutput{}, getErr
		}
	}

	history, err := s.consents.ListConsentsNewestFirst(ctx, s.readDB, targetID)
	if err != nil {
		return ListConsentsOutput{}, err
	}

	return ListConsentsOutput{
		EffectiveConsents: deriveEffectiveConsents(history),
		History:           history,
		ServiceVersion:    s.version,
	}, nil
}

// UpdateConsent appends a new immutable GDPR Art. 7 preference row for an
// optional Art. 6(1)(a) purpose (single-click withdrawal or grant), emits a
// non-PII user.consent.updated outbox event, and records a zero-PII audit log
// (ADR-0025).
func (s *GdprService) UpdateConsent(ctx context.Context, in UpdateConsentInput) (UpdateConsentOutput, error) {
	ctx, corrID := resolveCorrelationID(ctx, in.Actor.CorrelationID)
	now := s.now()

	if !in.Purpose.IsValid() {
		return UpdateConsentOutput{}, fmt.Errorf("%w: invalid consent purpose %q", domain.ErrInvalidArgument, in.Purpose)
	}
	if !in.Purpose.IsOptionalArt6a() {
		return UpdateConsentOutput{}, fmt.Errorf("%w: consent purpose %q cannot be toggled via UpdateConsent", domain.ErrInvalidArgument, in.Purpose)
	}

	actorUser, _, err := s.loadGdprActor(ctx, s.readDB, in.Actor, now)
	if err != nil {
		return UpdateConsentOutput{}, err
	}

	policyVersion, policyDigest, err := s.resolvePolicyVersionForUpdate(ctx, actorUser.ID, in.PolicyVersion, in.PolicyContentSHA384)
	if err != nil {
		return UpdateConsentOutput{}, err
	}
	consentSource, err := resolveSelfServiceConsentSource(in.Source)
	if err != nil {
		return UpdateConsentOutput{}, err
	}

	consentID, err := uuid.NewV7()
	if err != nil {
		return UpdateConsentOutput{}, fmt.Errorf("generate consent UUIDv7: %w", err)
	}
	entry := domain.UserConsent{
		ID:                  consentID,
		UserID:              actorUser.ID,
		Purpose:             in.Purpose,
		Granted:             in.Granted,
		PolicyVersion:       policyVersion,
		PolicyContentSHA384: policyDigest,
		Source:              consentSource,
		RecordedAt:          now,
	}

	var effective []domain.UserConsent
	err = runTx(ctx, s.tx, func(txCtx context.Context, tx repository.DBTX) error {
		if appErr := s.consents.AppendConsents(txCtx, tx, []domain.UserConsent{entry}); appErr != nil {
			return appErr
		}
		history, listErr := s.consents.ListConsentsNewestFirst(txCtx, tx, actorUser.ID)
		if listErr != nil {
			return listErr
		}
		effective = deriveEffectiveConsents(history)

		role := actorUser.Role
		if auditErr := recordAudit(txCtx, s.audit, tx, domain.AuditEntry{
			ActorUserID:    &actorUser.ID,
			ActorRole:      &role,
			Action:         "USER_CONSENT_UPDATED",
			TargetType:     "user_consent",
			TargetID:       &consentID,
			CorrelationID:  corrID,
			ServiceVersion: s.version,
			NewState: map[string]any{
				"purpose": string(in.Purpose),
				"granted": in.Granted,
			},
			Metadata: map[string]any{
				"policy_version": policyVersion,
				"policy_sha384":  policyDigest,
				"source":         string(consentSource),
			},
		}); auditErr != nil {
			return auditErr
		}

		return enqueueConsentUpdatedEvent(txCtx, s.outbox, tx, s.version, corrID, entry)
	})
	if err != nil {
		return UpdateConsentOutput{}, err
	}

	return UpdateConsentOutput{
		Consent:           entry,
		EffectiveConsents: effective,
		ServiceVersion:    s.version,
	}, nil
}

// AcknowledgePrivacyPolicy appends an immutable GDPR Art. 13/14 Privacy Policy
// re-acknowledgment receipt carrying policy_version and policy_content_sha384
// and emits user.consent.updated (ADR-0025).
func (s *GdprService) AcknowledgePrivacyPolicy(ctx context.Context, in AcknowledgePrivacyPolicyInput) (AcknowledgePrivacyPolicyOutput, error) {
	ctx, corrID := resolveCorrelationID(ctx, in.Actor.CorrelationID)
	now := s.now()

	actorUser, _, err := s.loadGdprActor(ctx, s.readDB, in.Actor, now)
	if err != nil {
		return AcknowledgePrivacyPolicyOutput{}, err
	}
	policyVersion, policyDigest, err := domain.ValidatePolicyVersionAndDigest(in.PolicyVersion, in.PolicyContentSHA384)
	if err != nil {
		return AcknowledgePrivacyPolicyOutput{}, err
	}
	consentSource, err := resolveSelfServiceConsentSource(in.Source)
	if err != nil {
		return AcknowledgePrivacyPolicyOutput{}, err
	}

	consentID, err := uuid.NewV7()
	if err != nil {
		return AcknowledgePrivacyPolicyOutput{}, fmt.Errorf("generate privacy policy receipt UUIDv7: %w", err)
	}
	entry := domain.UserConsent{
		ID:                  consentID,
		UserID:              actorUser.ID,
		Purpose:             domain.ConsentPurposePrivacyNoticeAcknowledged,
		Granted:             true,
		PolicyVersion:       policyVersion,
		PolicyContentSHA384: policyDigest,
		Source:              consentSource,
		RecordedAt:          now,
	}

	err = runTx(ctx, s.tx, func(txCtx context.Context, tx repository.DBTX) error {
		if appErr := s.consents.AppendConsents(txCtx, tx, []domain.UserConsent{entry}); appErr != nil {
			return appErr
		}

		role := actorUser.Role
		if auditErr := recordAudit(txCtx, s.audit, tx, domain.AuditEntry{
			ActorUserID:    &actorUser.ID,
			ActorRole:      &role,
			Action:         "PRIVACY_POLICY_ACKNOWLEDGED",
			TargetType:     "user_consent",
			TargetID:       &consentID,
			CorrelationID:  corrID,
			ServiceVersion: s.version,
			NewState: map[string]any{
				"purpose": string(domain.ConsentPurposePrivacyNoticeAcknowledged),
				"granted": true,
			},
			Metadata: map[string]any{
				"policy_version": policyVersion,
				"policy_sha384":  policyDigest,
				"source":         string(consentSource),
			},
		}); auditErr != nil {
			return auditErr
		}

		return enqueueConsentUpdatedEvent(txCtx, s.outbox, tx, s.version, corrID, entry)
	})
	if err != nil {
		return AcknowledgePrivacyPolicyOutput{}, err
	}

	return AcknowledgePrivacyPolicyOutput{
		Consent:        entry,
		ServiceVersion: s.version,
	}, nil
}

// RequestDataExport authenticates the data subject via password or fresh MFA
// step-up, enforces single-active-request and GDPR_EXPORT_COOLDOWN limits,
// assembles a deterministic princesspink.gdpr.export.v1 UTF-8 JSON bundle
// containing the Art. 15(1)(a)-(h) processing manifest plus user_admin.* and
// optional federated context data (strictly excluding secrets and third-party
// PII), seals it via per-user user_pii_dek with a 72h TTL, and records the
// completed ACCESS_EXPORT DSR (ADR-0024, ADR-0025).
func (s *GdprService) RequestDataExport(ctx context.Context, in RequestDataExportInput) (RequestDataExportOutput, error) {
	ctx, corrID := resolveCorrelationID(ctx, in.Actor.CorrelationID)
	now := s.now()

	actorUser, actorSess, err := s.loadGdprActor(ctx, s.readDB, in.Actor, now)
	if err != nil {
		return RequestDataExportOutput{}, err
	}

	currentPassword := ""
	if in.CurrentPassword != nil {
		currentPassword = *in.CurrentPassword
	}
	totpUsage, err := verifySensitiveUserReauth(
		ctx,
		s.readDB,
		s.passwords,
		s.mfa,
		s.totp,
		s.cfg.AuthPolicy,
		actorUser,
		actorSess,
		in.Actor,
		currentPassword,
		in.TOTPCode,
		true,
		now,
	)
	if err != nil {
		return RequestDataExportOutput{}, err
	}

	if preErr := s.checkExportEligibility(ctx, s.readDB, actorUser.ID, now); preErr != nil {
		return RequestDataExportOutput{}, preErr
	}

	remoteSections, err := s.collectFederatedSections(ctx, UserDataExportContextRequest{
		UserID:        actorUser.ID,
		Role:          actorUser.Role,
		CorrelationID: corrID,
	})
	if err != nil {
		return RequestDataExportOutput{}, err
	}

	requestID, err := uuid.NewV7()
	if err != nil {
		return RequestDataExportOutput{}, fmt.Errorf("generate gdpr_requests UUIDv7: %w", err)
	}
	artifactID, err := uuid.NewV7()
	if err != nil {
		return RequestDataExportOutput{}, fmt.Errorf("generate gdpr_export_artifacts UUIDv7: %w", err)
	}

	var (
		persistedReq      repository.StoredGdprRequest
		persistedArtifact repository.StoredGdprExportArtifact
	)
	err = runTx(ctx, s.tx, func(txCtx context.Context, tx repository.DBTX) error {
		lockedUser, lockErr := s.users.GetUserByIDForUpdate(txCtx, tx, actorUser.ID)
		if lockErr != nil {
			return lockErr
		}
		if lockedUser.Status == domain.AccountStatusBanned ||
			lockedUser.Status == domain.AccountStatusDeleted ||
			lockedUser.Status == domain.AccountStatusSuspended ||
			lockedUser.Status == domain.AccountStatusPendingVerification {
			return fmt.Errorf("%w: actor account is not eligible for data export", domain.ErrUnauthenticated)
		}

		if totpUsage != nil {
			advanced, advErr := s.mfa.AdvanceTOTPTimestep(txCtx, tx, totpUsage.credentialID, lockedUser.ID, totpUsage.timestep)
			if advErr != nil {
				return advErr
			}
			if !advanced {
				return fmt.Errorf("%w: TOTP verification code has already been used", domain.ErrUnauthenticated)
			}
		}

		if raceErr := s.checkExportEligibility(txCtx, tx, lockedUser.ID, now); raceErr != nil {
			return raceErr
		}

		keyRec, keyErr := s.erasureKeys.Get(txCtx, tx, lockedUser.ID)
		if keyErr != nil {
			return fmt.Errorf("load erasure key for data export: %w", keyErr)
		}
		if keyRec.Status == domain.ErasureKeyStatusShredded {
			return fmt.Errorf("%w: account PII key has been shredded", domain.ErrFailedPrecondition)
		}

		profile, decErr := decryptStoredUser(txCtx, tx, s.erasureKeys, s.erasureKeyMgr, lockedUser)
		if decErr != nil {
			return decErr
		}
		consentHistory, consErr := s.consents.ListConsentsNewestFirst(txCtx, tx, lockedUser.ID)
		if consErr != nil {
			return consErr
		}
		snapshot, snapErr := s.gdpr.CollectUserAdminExportSnapshot(txCtx, tx, lockedUser.ID)
		if snapErr != nil {
			return snapErr
		}

		payloadJSON, includedContexts, buildErr := s.assembleExportJSON(
			txCtx,
			requestID,
			now,
			profile,
			keyRec,
			consentHistory,
			snapshot,
			remoteSections,
		)
		if buildErr != nil {
			return buildErr
		}
		if secErr := validateRemoteSectionsZeroSecretsAndThirdPartyPII(remoteSections, lockedUser.ID); secErr != nil {
			return secErr
		}
		if secErr := validateExportPayloadZeroSecrets(payloadJSON); secErr != nil {
			return secErr
		}

		sum := sha512.Sum384(payloadJSON)
		payloadSHA384 := hex.EncodeToString(sum[:])

		payloadEnc, sealErr := s.erasureKeyMgr.SealUserPIIWithRecord(
			txCtx,
			keyRec,
			uacrypto.PIIColumnGdprExportPayload,
			artifactID,
			payloadJSON,
		)
		if sealErr != nil {
			return fmt.Errorf("seal gdpr_export_artifacts.payload_enc: %w", sealErr)
		}

		dueAt := now.Add(gdprRequestDueDuration)
		completedAt := now
		expiresAt := now.Add(s.exportTTL())

		var persistErr error
		persistedReq, persistedArtifact, persistErr = s.gdpr.CreateAccessExportRequestAndArtifact(
			txCtx,
			tx,
			repository.StoredGdprRequest{
				ID:                 requestID,
				UserID:             lockedUser.ID,
				Type:               domain.GdprRequestTypeAccessExport,
				Status:             domain.GdprRequestStatusCompleted,
				GroundsCode:        "ART_15_20_SELF_SERVICE",
				ResolutionReason:   "AUTO_ASSEMBLED_JSON_V1",
				RequestedByActorID: lockedUser.ID,
				RequestedAt:        now,
				DueAt:              dueAt,
				CompletedAt:        &completedAt,
				UpdatedAt:          now,
			},
			repository.StoredGdprExportArtifact{
				ID:                  artifactID,
				RequestID:           requestID,
				UserID:              lockedUser.ID,
				ExportFormat:        gdprExportFormatJSONV1,
				ExportSchemaVersion: gdprExportSchemaVersionV1,
				IncludedContexts:    includedContexts,
				PayloadEnc:          payloadEnc,
				PayloadSHA384:       payloadSHA384,
				PayloadSizeBytes:    int64(len(payloadJSON)),
				GeneratedAt:         now,
				ExpiresAt:           expiresAt,
			},
		)
		if persistErr != nil {
			return persistErr
		}

		role := lockedUser.Role
		if auditErr := recordAudit(txCtx, s.audit, tx, domain.AuditEntry{
			ActorUserID:    &lockedUser.ID,
			ActorRole:      &role,
			Action:         "USER_GDPR_EXPORT_GENERATED",
			TargetType:     "gdpr_request",
			TargetID:       &requestID,
			CorrelationID:  corrID,
			ServiceVersion: s.version,
			NewState: map[string]any{
				"request_type": string(domain.GdprRequestTypeAccessExport),
				"status":       string(domain.GdprRequestStatusCompleted),
			},
			Metadata: map[string]any{
				"export_format":     gdprExportFormatJSONV1,
				"export_sha384":     payloadSHA384,
				"export_size_bytes": len(payloadJSON),
				"expires_at":        expiresAt.UTC().Format(time.RFC3339Nano),
			},
		}); auditErr != nil {
			return auditErr
		}

		return enqueueDomainEvent(txCtx, s.outbox, tx, SubjectUserGdprExportRequested, s.version, corrID, now, &useradminv1.UserGdprExportRequestedEvent{
			RequestId:   &commonv1.Uuid{Value: requestID.String()},
			UserId:      &commonv1.Uuid{Value: lockedUser.ID.String()},
			RequestedAt: timestamppb.New(now),
			DueAt:       timestamppb.New(dueAt),
		})
	})
	if err != nil {
		return RequestDataExportOutput{}, err
	}

	s.recordSLAMetric(ctx, domain.GdprRequestTypeAccessExport, persistedReq.Status)

	reqDomain, err := s.toDomainGdprRequest(ctx, s.readDB, persistedReq)
	if err != nil {
		return RequestDataExportOutput{}, err
	}

	return RequestDataExportOutput{
		Request:        reqDomain,
		Artifact:       persistedArtifact.ToDomain(),
		ServiceVersion: s.version,
	}, nil
}

// GetDataExportStatus returns workflow metadata for an ACCESS_EXPORT DSR and
// its associated artifact metadata (never payload bytes). Permitted for the
// owning data subject or an MFA-verified ACTIVE SYSTEM_ADMIN in FULL scope.
func (s *GdprService) GetDataExportStatus(ctx context.Context, in GetDataExportStatusInput) (GetDataExportStatusOutput, error) {
	ctx, _ = resolveCorrelationID(ctx, in.Actor.CorrelationID)
	now := s.now()

	_, req, err := s.loadAccessExportRequest(ctx, in.Actor, in.RequestID, true, now)
	if err != nil {
		return GetDataExportStatusOutput{}, err
	}

	reqDomain, err := s.toDomainGdprRequest(ctx, s.readDB, req)
	if err != nil {
		return GetDataExportStatusOutput{}, err
	}

	var artifactPtr *domain.GdprExportArtifact
	storedArt, artErr := s.gdpr.GetExportArtifactByRequestID(ctx, s.readDB, req.ID)
	if artErr == nil {
		domArt := storedArt.ToDomain()
		artifactPtr = &domArt
	} else if !errors.Is(artErr, domain.ErrNotFound) {
		return GetDataExportStatusOutput{}, artErr
	}

	return GetDataExportStatusOutput{
		Request:        reqDomain,
		Artifact:       artifactPtr,
		EvaluatedAt:    now,
		ServiceVersion: s.version,
	}, nil
}

// DownloadDataExport decrypts the owning data subject's encrypted export
// artifact, verifies its SHA-384 integrity digest, stamps downloaded_at, and
// records a zero-PII accountability log. Rejects expired or purged exports after
// the 72h retention TTL (ADR-0024, ADR-0025).
func (s *GdprService) DownloadDataExport(ctx context.Context, in DownloadDataExportInput) (DownloadDataExportOutput, error) {
	ctx, corrID := resolveCorrelationID(ctx, in.Actor.CorrelationID)
	now := s.now()

	actorUser, req, err := s.loadAccessExportRequest(ctx, in.Actor, in.RequestID, false, now)
	if err != nil {
		return DownloadDataExportOutput{}, err
	}

	var (
		domArtifact domain.GdprExportArtifact
		payloadJSON []byte
	)
	err = runTx(ctx, s.tx, func(txCtx context.Context, tx repository.DBTX) error {
		storedArt, artErr := s.gdpr.GetExportArtifactByRequestID(txCtx, tx, req.ID)
		if artErr != nil {
			return artErr
		}
		if storedArt.PurgedAt != nil || len(storedArt.PayloadEnc) == 0 || !storedArt.ExpiresAt.After(now) {
			return fmt.Errorf("%w: data export artifact has expired or been purged after its retention TTL", domain.ErrFailedPrecondition)
		}

		downloadedAt, markErr := s.gdpr.MarkExportArtifactDownloaded(txCtx, tx, storedArt.ID, actorUser.ID, now)
		if markErr != nil {
			if errors.Is(markErr, domain.ErrNotFound) {
				return fmt.Errorf("%w: data export artifact has expired or been purged after its retention TTL", domain.ErrFailedPrecondition)
			}
			return markErr
		}

		keyRec, keyErr := s.erasureKeys.Get(txCtx, tx, actorUser.ID)
		if keyErr != nil {
			return fmt.Errorf("load erasure key for export download: %w", keyErr)
		}
		if keyRec.Status == domain.ErasureKeyStatusShredded {
			return fmt.Errorf("%w: account PII key has been shredded", domain.ErrFailedPrecondition)
		}

		opened, openErr := s.erasureKeyMgr.OpenUserPIIWithRecord(
			txCtx,
			keyRec,
			uacrypto.PIIColumnGdprExportPayload,
			storedArt.ID,
			storedArt.PayloadEnc,
		)
		if openErr != nil {
			return fmt.Errorf("decrypt export artifact payload: %w", openErr)
		}
		sum := sha512.Sum384(opened)
		actualDigest := hex.EncodeToString(sum[:])
		if subtle.ConstantTimeCompare([]byte(actualDigest), []byte(storedArt.PayloadSHA384)) != 1 {
			return fmt.Errorf("%w: export payload integrity verification failed", domain.ErrFailedPrecondition)
		}

		payloadJSON = opened
		domArtifact = storedArt.ToDomain()
		domArtifact.DownloadedAt = &downloadedAt

		role := actorUser.Role
		return recordAudit(txCtx, s.audit, tx, domain.AuditEntry{
			ActorUserID:    &actorUser.ID,
			ActorRole:      &role,
			Action:         "USER_GDPR_EXPORT_DOWNLOADED",
			TargetType:     "gdpr_export_artifact",
			TargetID:       &storedArt.ID,
			CorrelationID:  corrID,
			ServiceVersion: s.version,
			Metadata: map[string]any{
				"request_id":        req.ID.String(),
				"export_format":     storedArt.ExportFormat,
				"export_sha384":     storedArt.PayloadSHA384,
				"export_size_bytes": storedArt.PayloadSizeBytes,
			},
		})
	})
	if err != nil {
		return DownloadDataExportOutput{}, err
	}

	return DownloadDataExportOutput{
		Artifact:       domArtifact,
		PayloadJSON:    payloadJSON,
		ServiceVersion: s.version,
	}, nil
}

func (s *GdprService) loadAccessExportRequest(
	ctx context.Context,
	actor Actor,
	requestID uuid.UUID,
	allowAdminCrossUser bool,
	now time.Time,
) (repository.StoredUser, repository.StoredGdprRequest, error) {
	if requestID.IsNil() {
		return repository.StoredUser{}, repository.StoredGdprRequest{}, fmt.Errorf("%w: request_id must not be nil", domain.ErrInvalidArgument)
	}
	actorUser, actorSess, err := s.loadGdprActor(ctx, s.readDB, actor, now)
	if err != nil {
		return repository.StoredUser{}, repository.StoredGdprRequest{}, err
	}
	req, err := s.gdpr.GetGdprRequestByID(ctx, s.readDB, requestID)
	if err != nil {
		return repository.StoredUser{}, repository.StoredGdprRequest{}, err
	}
	if req.Type != domain.GdprRequestTypeAccessExport {
		return repository.StoredUser{}, repository.StoredGdprRequest{}, domain.ErrNotFound
	}
	if req.UserID != actorUser.ID {
		if !allowAdminCrossUser {
			return repository.StoredUser{}, repository.StoredGdprRequest{}, fmt.Errorf("%w: data exports may only be downloaded by the owning user", domain.ErrPermissionDenied)
		}
		if adminErr := s.requireAdminFullRead(actorUser, actorSess); adminErr != nil {
			return repository.StoredUser{}, repository.StoredGdprRequest{}, adminErr
		}
	}
	return actorUser, req, nil
}

func (s *GdprService) loadGdprActor(
	ctx context.Context,
	db repository.DBTX,
	actor Actor,
	now time.Time,
) (repository.StoredUser, *repository.StoredSession, error) {
	return loadAuthenticatedActor(ctx, db, s.users, s.sessions, actor, true, now)
}

func (s *GdprService) requireAdminFullRead(actorUser repository.StoredUser, actorSess *repository.StoredSession) error {
	if actorUser.Role != domain.RoleSystemAdmin || actorUser.Status != domain.AccountStatusActive {
		return fmt.Errorf("%w: cross-user GDPR inspection requires active SYSTEM_ADMIN", domain.ErrPermissionDenied)
	}
	if actorSess != nil && actorSess.Scope != domain.SessionScopeFull {
		return fmt.Errorf("%w: FULL session scope is required for administrative GDPR inspection", domain.ErrPermissionDenied)
	}
	if s.cfg.AuthPolicy.RequireAdminMFA && (!actorUser.MFAEnabled || (actorSess != nil && actorSess.MFAVerifiedAt == nil)) {
		return fmt.Errorf("%w: MFA verification is required for SYSTEM_ADMIN GDPR inspection", domain.ErrPermissionDenied)
	}
	return nil
}

func (s *GdprService) resolvePolicyVersionForUpdate(
	ctx context.Context,
	userID uuid.UserID,
	rawVersion string,
	rawDigest string,
) (string, string, error) {
	vTrim := strings.TrimSpace(rawVersion)
	dTrim := strings.TrimSpace(rawDigest)
	if vTrim != "" || dTrim != "" {
		return domain.ValidatePolicyVersionAndDigest(vTrim, dTrim)
	}
	history, err := s.consents.ListConsentsNewestFirst(ctx, s.readDB, userID)
	if err != nil {
		return "", "", err
	}
	for _, rec := range history {
		if rec.Purpose == domain.ConsentPurposePrivacyNoticeAcknowledged && rec.PolicyVersion != "" && rec.PolicyContentSHA384 != "" {
			return rec.PolicyVersion, rec.PolicyContentSHA384, nil
		}
	}
	for _, rec := range history {
		if rec.PolicyVersion != "" && rec.PolicyContentSHA384 != "" {
			return rec.PolicyVersion, rec.PolicyContentSHA384, nil
		}
	}
	return "", "", fmt.Errorf("%w: policy_version and policy_content_sha384 are required", domain.ErrInvalidArgument)
}

func (s *GdprService) checkExportEligibility(ctx context.Context, db repository.DBTX, userID uuid.UserID, now time.Time) error {
	open, err := s.gdpr.HasOpenGdprRequest(ctx, db, userID, domain.GdprRequestTypeAccessExport)
	if err != nil {
		return err
	}
	if open {
		return fmt.Errorf("%w: an active personal data export request is already in progress", domain.ErrConflict)
	}

	if cooldown := s.cfg.GDPR.ExportCooldown; cooldown > 0 {
		latest, artErr := s.gdpr.GetLatestExportArtifactForUser(ctx, db, userID)
		if artErr == nil {
			elapsed := now.Sub(latest.GeneratedAt)
			if elapsed < cooldown {
				retryAt := latest.GeneratedAt.Add(cooldown).UTC().Format(time.RFC3339)
				return fmt.Errorf("%w: personal data export cooldown active until %s", domain.ErrRateLimited, retryAt)
			}
		} else if !errors.Is(artErr, domain.ErrNotFound) {
			return artErr
		}
	}
	return nil
}

func (s *GdprService) collectFederatedSections(
	ctx context.Context,
	req UserDataExportContextRequest,
) ([]UserDataExportSection, error) {
	if len(s.exportCollectors) == 0 {
		return nil, nil
	}
	timeout := s.cfg.Upstreams.ExportCollectorCallTimeout
	if timeout <= 0 {
		timeout = defaultExportCollectorTimeout
	}
	collectCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	sections := make([]UserDataExportSection, len(s.exportCollectors))
	g, gCtx := errgroup.WithContext(collectCtx)
	g.SetLimit(defaultExportCollectorMaxWorkers)

	for i, collector := range s.exportCollectors {
		g.Go(func() error {
			sec, err := collector.CollectUserData(gCtx, req)
			if err != nil {
				return fmt.Errorf("collect %s export data: %w", collector.ContextName(), err)
			}
			if sec.ContextName == "" {
				sec.ContextName = collector.ContextName()
			}
			sections[i] = sec
			return nil
		})
	}
	if err := g.Wait(); err != nil {
		return nil, err
	}
	return sections, nil
}

func (s *GdprService) toDomainGdprRequest(
	ctx context.Context,
	db repository.DBTX,
	stored repository.StoredGdprRequest,
) (domain.GdprRequest, error) {
	statement := ""
	if len(stored.UserStatementEnc) > 0 {
		keyRec, err := s.erasureKeys.Get(ctx, db, stored.UserID)
		if err != nil {
			return domain.GdprRequest{}, fmt.Errorf("load erasure key for gdpr request statement: %w", err)
		}
		if keyRec.Status != domain.ErasureKeyStatusShredded {
			plain, openErr := s.erasureKeyMgr.OpenUserPIIWithRecord(
				ctx,
				keyRec,
				uacrypto.PIIColumnGdprRequestUserStatement,
				stored.ID,
				stored.UserStatementEnc,
			)
			if openErr != nil {
				return domain.GdprRequest{}, fmt.Errorf("decrypt gdpr request statement: %w", openErr)
			}
			statement = string(plain)
		}
	}
	return domain.GdprRequest{
		ID:                       stored.ID,
		UserID:                   stored.UserID,
		Type:                     stored.Type,
		Status:                   stored.Status,
		GroundsCode:              stored.GroundsCode,
		UserStatement:            statement,
		ResolutionReason:         stored.ResolutionReason,
		LegalHoldBasis:           stored.LegalHoldBasis,
		RequestedByActorID:       stored.RequestedByActorID,
		ResolvedByAdminID:        stored.ResolvedByAdminID,
		RequestedAt:              stored.RequestedAt,
		DueAt:                    stored.DueAt,
		ExtendedDueAt:            stored.ExtendedDueAt,
		ExecuteAfter:             stored.ExecuteAfter,
		CompletedAt:              stored.CompletedAt,
		UpdatedAt:                stored.UpdatedAt,
		RecipientAcknowledgments: append([]domain.GdprRecipientAcknowledgment(nil), stored.RecipientAcknowledgments...),
	}, nil
}

var canonicalConsentPurposeOrder = []domain.ConsentPurpose{
	domain.ConsentPurposePrivacyNoticeAcknowledged,
	domain.ConsentPurposeAgeThresholdAttested,
	domain.ConsentPurposeOptionalCommunityDisplay,
	domain.ConsentPurposeOptionalProductCommunications,
}

func resolveSelfServiceConsentSource(raw *domain.ConsentSource) (domain.ConsentSource, error) {
	if raw == nil || *raw == "" {
		return domain.ConsentSourceAPI, nil
	}
	switch *raw {
	case domain.ConsentSourceAccountPrivacyUI, domain.ConsentSourceAPI:
		return *raw, nil
	default:
		return "", fmt.Errorf("%w: invalid self-service consent source %q", domain.ErrInvalidArgument, *raw)
	}
}

func deriveEffectiveConsents(newestFirst []domain.UserConsent) []domain.UserConsent {
	seen := make(map[domain.ConsentPurpose]domain.UserConsent, len(canonicalConsentPurposeOrder))
	for _, rec := range newestFirst {
		if _, exists := seen[rec.Purpose]; !exists {
			seen[rec.Purpose] = rec
		}
	}
	out := make([]domain.UserConsent, 0, len(seen))
	for _, purpose := range canonicalConsentPurposeOrder {
		if rec, ok := seen[purpose]; ok {
			out = append(out, rec)
		}
	}
	return out
}

func enqueueConsentUpdatedEvent(
	ctx context.Context,
	outbox OutboxEnqueuer,
	tx repository.DBTX,
	serviceVersion string,
	correlationID uuid.CorrelationID,
	entry domain.UserConsent,
) error {
	return enqueueDomainEvent(ctx, outbox, tx, SubjectUserConsentUpdated, serviceVersion, correlationID, entry.RecordedAt, &useradminv1.UserConsentUpdatedEvent{
		ConsentId:     &commonv1.Uuid{Value: entry.ID.String()},
		UserId:        &commonv1.Uuid{Value: entry.UserID.String()},
		Purpose:       domainConsentPurposeToProto(entry.Purpose),
		Granted:       entry.Granted,
		PolicyVersion: entry.PolicyVersion,
		RecordedAt:    timestamppb.New(entry.RecordedAt.UTC()),
	})
}

// --- Art. 15(1)(a)-(h) & Art. 20 Portable JSON Export Schema ---

type gdprExportDocument struct {
	SchemaVersion      string                     `json:"schema_version"`
	ExportFormat       string                     `json:"export_format"`
	ExportedAt         time.Time                  `json:"exported_at"`
	RequestID          string                     `json:"request_id"`
	DataSubjectID      string                     `json:"data_subject_id"`
	IncludedContexts   []string                   `json:"included_contexts"`
	ProcessingManifest gdprProcessingManifest     `json:"processing_manifest"`
	Contexts           map[string]json.RawMessage `json:"contexts"`
}

type gdprProcessingManifest struct {
	Controller                   string                       `json:"controller"`
	DataResidency                string                       `json:"data_residency"`
	Purposes                     []gdprProcessingPurposeEntry `json:"purposes"`
	PersonalDataCategories       []string                     `json:"personal_data_categories"`
	RecipientCategories          []string                     `json:"recipient_categories"`
	RetentionSchedule            gdprRetentionSchedule        `json:"retention_schedule"`
	DataSubjectRights            []string                     `json:"data_subject_rights"`
	SupervisoryAuthorityRight    string                       `json:"supervisory_authority_complaint_right"`
	DataSource                   string                       `json:"data_source"`
	AutomatedDecisionMakingArt22 gdprAutomatedDecisionNotice  `json:"automated_decision_making_art22"`
}

type gdprProcessingPurposeEntry struct {
	Purpose     string `json:"purpose"`
	LawfulBasis string `json:"lawful_basis"`
	Description string `json:"description"`
}

type gdprRetentionSchedule struct {
	ErasureGracePeriodHours int `json:"erasure_grace_period_hours"`
	ExportArtifactTTLHours  int `json:"export_artifact_ttl_hours"`
	ExportCooldownHours     int `json:"export_cooldown_hours"`
	SessionRetentionDays    int `json:"session_retention_days"`
	AuditRetentionDays      int `json:"audit_retention_days"`
	BanHoldRetentionDays    int `json:"ban_hold_retention_days"`
}

type gdprAutomatedDecisionNotice struct {
	Performed bool   `json:"performed"`
	Summary   string `json:"summary"`
}

type gdprUserAdminExportContext struct {
	Profile                     gdprExportProfile           `json:"profile"`
	Consents                    gdprExportConsents          `json:"consents"`
	MFAFactors                  []gdprExportMFAFactor       `json:"mfa_factors"`
	RecoveryCodesRemainingCount int                         `json:"recovery_codes_remaining_count"`
	Sessions                    []gdprExportSession         `json:"sessions"`
	GdprRequests                []gdprExportRequestItem     `json:"gdpr_requests"`
	GroupMemberships            []gdprExportGroupMembership `json:"group_memberships"`
	GmPromotions                []gdprExportGmPromotion     `json:"gm_promotions"`
	Bans                        []gdprExportBan             `json:"bans"`
	AuditSummary                []gdprExportAuditItem       `json:"audit_summary"`
}

type gdprExportProfile struct {
	UserID          string     `json:"user_id"`
	Email           string     `json:"email"`
	DisplayName     string     `json:"display_name"`
	Role            string     `json:"role"`
	Status          string     `json:"status"`
	MFAEnabled      bool       `json:"mfa_enabled"`
	EmailVerifiedAt *time.Time `json:"email_verified_at,omitempty"`
	ErasedAt        *time.Time `json:"erased_at,omitempty"`
	CreatedAt       time.Time  `json:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at"`
}

type gdprExportConsents struct {
	Effective []gdprExportConsentItem `json:"effective"`
	History   []gdprExportConsentItem `json:"history"`
}

type gdprExportConsentItem struct {
	ConsentID           string    `json:"consent_id"`
	Purpose             string    `json:"purpose"`
	Granted             bool      `json:"granted"`
	PolicyVersion       string    `json:"policy_version"`
	PolicyContentSHA384 string    `json:"policy_content_sha384"`
	Source              string    `json:"source"`
	RecordedAt          time.Time `json:"recorded_at"`
}

type gdprExportMFAFactor struct {
	FactorID   string     `json:"factor_id"`
	Method     string     `json:"method"`
	VerifiedAt *time.Time `json:"verified_at,omitempty"`
	CreatedAt  time.Time  `json:"created_at"`
}

type gdprExportSession struct {
	SessionID      string     `json:"session_id"`
	SessionScope   string     `json:"session_scope"`
	IPPrefix       string     `json:"ip_prefix,omitempty"`
	MFAVerifiedAt  *time.Time `json:"mfa_verified_at,omitempty"`
	LastPresenceAt time.Time  `json:"last_presence_at"`
	ExpiresAt      time.Time  `json:"expires_at"`
	RevokedAt      *time.Time `json:"revoked_at,omitempty"`
	RevokedReason  string     `json:"revoked_reason,omitempty"`
	CreatedAt      time.Time  `json:"created_at"`
}

type gdprExportRequestItem struct {
	RequestID        string     `json:"request_id"`
	RequestType      string     `json:"request_type"`
	Status           string     `json:"status"`
	GroundsCode      string     `json:"grounds_code,omitempty"`
	UserStatement    string     `json:"user_statement,omitempty"`
	ResolutionReason string     `json:"resolution_reason,omitempty"`
	LegalHoldBasis   string     `json:"legal_hold_basis,omitempty"`
	InitiatedBy      string     `json:"initiated_by"`
	ResolvedByAdmin  bool       `json:"resolved_by_admin"`
	RequestedAt      time.Time  `json:"requested_at"`
	DueAt            time.Time  `json:"due_at"`
	ExtendedDueAt    *time.Time `json:"extended_due_at,omitempty"`
	ExecuteAfter     *time.Time `json:"execute_after,omitempty"`
	CompletedAt      *time.Time `json:"completed_at,omitempty"`
	UpdatedAt        time.Time  `json:"updated_at"`
}

type gdprExportGroupMembership struct {
	MembershipID        string     `json:"membership_id"`
	GroupID             string     `json:"group_id"`
	GroupName           string     `json:"group_name"`
	GroupStatus         string     `json:"group_status"`
	MemberRole          string     `json:"member_role"`
	SelectedCharacterID *string    `json:"selected_character_id,omitempty"`
	SelectionLockedAt   *time.Time `json:"selection_locked_at,omitempty"`
	JoinedAt            time.Time  `json:"joined_at"`
	RemovedAt           *time.Time `json:"removed_at,omitempty"`
}

type gdprExportGmPromotion struct {
	RequestID         string     `json:"request_id"`
	Direction         string     `json:"direction"`
	Status            string     `json:"status"`
	OwnRequestNote    string     `json:"own_request_note,omitempty"`
	OwnDecisionReason string     `json:"own_decision_reason,omitempty"`
	DecidedAt         *time.Time `json:"decided_at,omitempty"`
	ExpiresAt         time.Time  `json:"expires_at"`
	CreatedAt         time.Time  `json:"created_at"`
}

type gdprExportBan struct {
	BanID              string     `json:"ban_id"`
	PriorRole          string     `json:"prior_role"`
	Reason             string     `json:"reason"`
	BannedAt           time.Time  `json:"banned_at"`
	RetentionExpiresAt *time.Time `json:"retention_expires_at,omitempty"`
	LiftedAt           *time.Time `json:"lifted_at,omitempty"`
	LiftReason         string     `json:"lift_reason,omitempty"`
}

type gdprExportAuditItem struct {
	AuditID        string         `json:"audit_id"`
	OccurredAt     time.Time      `json:"occurred_at"`
	Action         string         `json:"action"`
	TargetType     string         `json:"target_type"`
	TargetID       *string        `json:"target_id,omitempty"`
	GroupID        *string        `json:"group_id,omitempty"`
	ServiceVersion string         `json:"service_version"`
	OldState       map[string]any `json:"old_state,omitempty"`
	NewState       map[string]any `json:"new_state,omitempty"`
	Metadata       map[string]any `json:"metadata,omitempty"`
}

func (s *GdprService) assembleExportJSON(
	ctx context.Context,
	requestID uuid.UUID,
	exportedAt time.Time,
	profile domain.User,
	keyRec uacrypto.UserErasureKeyRecord,
	consentHistory []domain.UserConsent,
	snapshot repository.UserAdminExportSnapshot,
	remoteSections []UserDataExportSection,
) ([]byte, []string, error) {
	effectiveConsents := deriveEffectiveConsents(consentHistory)

	uaCtx := gdprUserAdminExportContext{
		Profile: gdprExportProfile{
			UserID:          profile.ID.String(),
			Email:           profile.Email,
			DisplayName:     profile.DisplayName,
			Role:            profile.Role.String(),
			Status:          profile.Status.String(),
			MFAEnabled:      profile.MFAEnabled,
			EmailVerifiedAt: profile.EmailVerifiedAt,
			ErasedAt:        profile.ErasedAt,
			CreatedAt:       profile.CreatedAt,
			UpdatedAt:       profile.UpdatedAt,
		},
		Consents: gdprExportConsents{
			Effective: toExportConsentItems(effectiveConsents),
			History:   toExportConsentItems(consentHistory),
		},
		MFAFactors:                  make([]gdprExportMFAFactor, 0, len(snapshot.MFAFactors)),
		RecoveryCodesRemainingCount: snapshot.RecoveryCodesRemainingCount,
		Sessions:                    make([]gdprExportSession, 0, len(snapshot.Sessions)),
		GdprRequests:                make([]gdprExportRequestItem, 0, len(snapshot.GdprRequests)),
		GroupMemberships:            make([]gdprExportGroupMembership, 0, len(snapshot.GroupMemberships)),
		GmPromotions:                make([]gdprExportGmPromotion, 0, len(snapshot.GmPromotions)),
		Bans:                        make([]gdprExportBan, 0, len(snapshot.UserBans)),
		AuditSummary:                make([]gdprExportAuditItem, 0, len(snapshot.AuditLogs)),
	}

	for _, mf := range snapshot.MFAFactors {
		uaCtx.MFAFactors = append(uaCtx.MFAFactors, gdprExportMFAFactor{
			FactorID:   mf.ID.String(),
			Method:     mf.Method.String(),
			VerifiedAt: mf.VerifiedAt,
			CreatedAt:  mf.CreatedAt,
		})
	}

	for _, sess := range snapshot.Sessions {
		ipPrefix := ""
		if len(sess.IPPrefixEnc) > 0 {
			plain, err := s.erasureKeyMgr.OpenUserPIIWithRecord(ctx, keyRec, uacrypto.PIIColumnSessionIPPrefix, sess.ID, sess.IPPrefixEnc)
			if err != nil {
				return nil, nil, fmt.Errorf("decrypt session ip_prefix for export: %w", err)
			}
			ipPrefix = string(plain)
		}
		uaCtx.Sessions = append(uaCtx.Sessions, gdprExportSession{
			SessionID:      sess.ID.String(),
			SessionScope:   sess.Scope.String(),
			IPPrefix:       ipPrefix,
			MFAVerifiedAt:  sess.MFAVerifiedAt,
			LastPresenceAt: sess.LastPresenceAt,
			ExpiresAt:      sess.ExpiresAt,
			RevokedAt:      sess.RevokedAt,
			RevokedReason:  sess.RevokedReason,
			CreatedAt:      sess.CreatedAt,
		})
	}

	for _, req := range snapshot.GdprRequests {
		stmt := ""
		if len(req.UserStatementEnc) > 0 {
			plain, err := s.erasureKeyMgr.OpenUserPIIWithRecord(ctx, keyRec, uacrypto.PIIColumnGdprRequestUserStatement, req.ID, req.UserStatementEnc)
			if err != nil {
				return nil, nil, fmt.Errorf("decrypt gdpr statement for export: %w", err)
			}
			stmt = string(plain)
		}
		legalHold := ""
		if req.LegalHoldBasis != nil {
			legalHold = req.LegalHoldBasis.String()
		}
		initiatedBy := "SELF"
		if req.RequestedByActorID != profile.ID {
			initiatedBy = "ADMINISTRATOR"
		}
		uaCtx.GdprRequests = append(uaCtx.GdprRequests, gdprExportRequestItem{
			RequestID:        req.ID.String(),
			RequestType:      req.Type.String(),
			Status:           req.Status.String(),
			GroundsCode:      req.GroundsCode,
			UserStatement:    stmt,
			ResolutionReason: req.ResolutionReason,
			LegalHoldBasis:   legalHold,
			InitiatedBy:      initiatedBy,
			ResolvedByAdmin:  req.ResolvedByAdminID != nil,
			RequestedAt:      req.RequestedAt,
			DueAt:            req.DueAt,
			ExtendedDueAt:    req.ExtendedDueAt,
			ExecuteAfter:     req.ExecuteAfter,
			CompletedAt:      req.CompletedAt,
			UpdatedAt:        req.UpdatedAt,
		})
	}

	for _, gm := range snapshot.GroupMemberships {
		var selCharStr *string
		if gm.SelectedCharacterID != nil {
			sVal := gm.SelectedCharacterID.String()
			selCharStr = &sVal
		}
		uaCtx.GroupMemberships = append(uaCtx.GroupMemberships, gdprExportGroupMembership{
			MembershipID:        gm.MembershipID.String(),
			GroupID:             gm.GroupID.String(),
			GroupName:           gm.GroupName,
			GroupStatus:         gm.GroupStatus.String(),
			MemberRole:          gm.MemberRole.String(),
			SelectedCharacterID: selCharStr,
			SelectionLockedAt:   gm.SelectionLockedAt,
			JoinedAt:            gm.JoinedAt,
			RemovedAt:           gm.RemovedAt,
		})
	}

	for _, promo := range snapshot.GmPromotions {
		ownNote := ""
		if promo.Direction == "OUTGOING" && len(promo.RequestNoteEnc) > 0 {
			plain, err := s.erasureKeyMgr.OpenUserPIIWithRecord(ctx, keyRec, uacrypto.PIIColumnGmPromotionRequestNote, promo.RequestID, promo.RequestNoteEnc)
			if err != nil {
				return nil, nil, fmt.Errorf("decrypt own promotion request note for export: %w", err)
			}
			ownNote = string(plain)
		}
		uaCtx.GmPromotions = append(uaCtx.GmPromotions, gdprExportGmPromotion{
			RequestID:         promo.RequestID.String(),
			Direction:         promo.Direction,
			Status:            promo.Status.String(),
			OwnRequestNote:    ownNote,
			OwnDecisionReason: promo.DecisionReason,
			DecidedAt:         promo.DecidedAt,
			ExpiresAt:         promo.ExpiresAt,
			CreatedAt:         promo.CreatedAt,
		})
	}

	for _, ban := range snapshot.UserBans {
		uaCtx.Bans = append(uaCtx.Bans, gdprExportBan{
			BanID:              ban.ID.String(),
			PriorRole:          ban.PriorRole.String(),
			Reason:             ban.Reason,
			BannedAt:           ban.BannedAt,
			RetentionExpiresAt: ban.RetentionExpiresAt,
			LiftedAt:           ban.LiftedAt,
			LiftReason:         ban.LiftReason,
		})
	}

	for _, aud := range snapshot.AuditLogs {
		var targetIDStr *string
		if aud.TargetID != nil && (aud.TargetType != "user" || *aud.TargetID == profile.ID.UUID()) {
			v := aud.TargetID.String()
			targetIDStr = &v
		}
		var groupIDStr *string
		if aud.GroupID != nil {
			v := aud.GroupID.String()
			groupIDStr = &v
		}
		uaCtx.AuditSummary = append(uaCtx.AuditSummary, gdprExportAuditItem{
			AuditID:        aud.ID.String(),
			OccurredAt:     aud.OccurredAt,
			Action:         aud.Action,
			TargetType:     aud.TargetType,
			TargetID:       targetIDStr,
			GroupID:        groupIDStr,
			ServiceVersion: aud.ServiceVersion,
			OldState:       sanitizeAuditMapForExport(aud.OldState, profile.ID),
			NewState:       sanitizeAuditMapForExport(aud.NewState, profile.ID),
			Metadata:       sanitizeAuditMapForExport(aud.Metadata, profile.ID),
		})
	}

	userAdminRaw, err := json.Marshal(uaCtx)
	if err != nil {
		return nil, nil, fmt.Errorf("marshal user_admin export context: %w", err)
	}

	contextsMap := map[string]json.RawMessage{
		"user_admin": userAdminRaw,
	}
	includedContexts := []string{"user_admin"}
	for _, sec := range remoteSections {
		trimmed := strings.TrimSpace(string(sec.Payload))
		if trimmed == "" || trimmed == "null" {
			continue
		}
		if !json.Valid(sec.Payload) {
			return nil, nil, fmt.Errorf("%w: federated collector %q produced invalid JSON", domain.ErrFailedPrecondition, sec.ContextName)
		}
		contextsMap[sec.ContextName] = sec.Payload
		includedContexts = append(includedContexts, sec.ContextName)
	}
	sort.Strings(includedContexts)

	doc := gdprExportDocument{
		SchemaVersion:    gdprExportSchemaVersionV1,
		ExportFormat:     gdprExportFormatJSONV1,
		ExportedAt:       exportedAt.UTC(),
		RequestID:        requestID.String(),
		DataSubjectID:    profile.ID.String(),
		IncludedContexts: includedContexts,
		ProcessingManifest: gdprProcessingManifest{
			Controller:    "PrincessPink Platform Operator",
			DataResidency: "EU/EEA (Azure European Regions)",
			Purposes: []gdprProcessingPurposeEntry{
				{
					Purpose:     "Account Authentication, RBAC & Session Security",
					LawfulBasis: "GDPR Art. 6(1)(b) Performance of a Contract & Art. 6(1)(f) Security",
					Description: "Provisioning user accounts, verifying credentials, enforcing MFA, and maintaining Group memberships.",
				},
				{
					Purpose:     "GDPR Consent & Data-Subject Rights Governance",
					LawfulBasis: "GDPR Art. 6(1)(c) Legal Obligation",
					Description: "Maintaining immutable proof-of-consent receipts, Art. 8 age attestation, DSR tracking, and zero-PII accountability logs.",
				},
				{
					Purpose:     "Optional Community Attribution & Product Communications",
					LawfulBasis: "GDPR Art. 6(1)(a) Consent (default false; single-click revocable)",
					Description: "Opt-in public community attribution and product announcements solely when explicitly enabled.",
				},
				{
					Purpose:     "Platform Abuse Prevention & Ban Anti-Evasion",
					LawfulBasis: "GDPR Art. 6(1)(f) Legitimate Interest / Art. 17(3)(e) Legal Claims",
					Description: "Preventing banned-account re-registration during bounded retention windows.",
				},
			},
			PersonalDataCategories: []string{
				"Account identity & role metadata (UUIDv7, role, status)",
				"Per-user AEAD-encrypted contact email & display name",
				"Authentication factor metadata (MFA method & verification timestamps; zero secrets)",
				"Session security records (scope, anonymized IP prefix when enabled, expiry)",
				"Immutable consent & Privacy Policy acknowledgments",
				"Campaign Group memberships & peer GM promotion metadata",
				"Non-PII security accountability audit log summary",
			},
			RecipientCategories: []string{
				"user-admin (Identity, RBAC, Sessions, GDPR Governance)",
				"frontend-gateway (Authenticated Browser Edge Proxy)",
				"character-registry (Gameplay Character Ownership & Lineages when PLAYER/GAME_MASTER)",
				"chat-service (World & Campaign Group Messaging when PLAYER/GAME_MASTER)",
				"website-service (Static Page Authorship & Publications when SYSTEM_ADMIN)",
				"gamification-service (Player XP & Opt-In Chronicles when PLAYER/GAME_MASTER)",
				"stats-aggregator (De-identified Read-Only Research Audit when SCIENTIST)",
			},
			RetentionSchedule: gdprRetentionSchedule{
				ErasureGracePeriodHours: int(s.cfg.GDPR.ErasureGracePeriod / time.Hour),
				ExportArtifactTTLHours:  int(s.exportTTL() / time.Hour),
				ExportCooldownHours:     int(s.cfg.GDPR.ExportCooldown / time.Hour),
				SessionRetentionDays:    s.cfg.GDPR.SessionRetentionDays,
				AuditRetentionDays:      s.cfg.GDPR.AuditRetentionDays,
				BanHoldRetentionDays:    s.cfg.GDPR.BanHoldRetentionDays,
			},
			DataSubjectRights: []string{
				"Art. 7(3): Withdraw optional Art. 6(1)(a) consents at any time",
				"Art. 15: Access personal data & processing metadata",
				"Art. 16: Rectify inaccurate display name or verified email address",
				"Art. 17: Request irreversible account erasure (crypto-shredding)",
				"Art. 18: Restrict processing to privacy self-service endpoints",
				"Art. 20: Receive personal data in structured JSON format",
				"Art. 21: Object to Art. 6(1)(f) processing",
			},
			SupervisoryAuthorityRight: "You have the right to lodge a complaint with a competent EU/EEA Data Protection Supervisory Authority under GDPR Art. 77.",
			DataSource:                "Directly provided by the data subject during registration/account updates and generated from platform security/session telemetry.",
			AutomatedDecisionMakingArt22: gdprAutomatedDecisionNotice{
				Performed: false,
				Summary:   "No automated decision-making or profiling producing legal or similarly significant effects within the meaning of GDPR Art. 22(1) is performed. Biological simulation rules apply solely to fictional RPG characters.",
			},
		},
		Contexts: contextsMap,
	}

	payload, err := json.Marshal(doc)
	if err != nil {
		return nil, nil, fmt.Errorf("marshal princesspink.gdpr.export.v1 bundle: %w", err)
	}
	return payload, includedContexts, nil
}

func toExportConsentItems(items []domain.UserConsent) []gdprExportConsentItem {
	out := make([]gdprExportConsentItem, 0, len(items))
	for _, c := range items {
		out = append(out, gdprExportConsentItem{
			ConsentID:           c.ID.String(),
			Purpose:             c.Purpose.String(),
			Granted:             c.Granted,
			PolicyVersion:       c.PolicyVersion,
			PolicyContentSHA384: c.PolicyContentSHA384,
			Source:              c.Source.String(),
			RecordedAt:          c.RecordedAt,
		})
	}
	return out
}

func sanitizeAuditMapForExport(src map[string]any, dataSubjectID uuid.UserID) map[string]any {
	if len(src) == 0 {
		return nil
	}
	out := make(map[string]any, len(src))
	selfStr := dataSubjectID.String()
	for k, v := range src {
		lower := strings.ToLower(strings.TrimSpace(k))
		if _, forbidden := forbiddenExportJSONKeys[lower]; forbidden {
			continue
		}
		if strings.HasSuffix(lower, "_user_id") ||
			strings.HasSuffix(lower, "_admin_id") ||
			strings.HasSuffix(lower, "_actor_id") {
			if lower == "user_id" {
				if s, ok := v.(string); ok && s == selfStr {
					out[k] = v
				}
			}
			continue
		}
		if nested, ok := v.(map[string]any); ok {
			cleaned := sanitizeAuditMapForExport(nested, dataSubjectID)
			if len(cleaned) > 0 {
				out[k] = cleaned
			}
			continue
		}
		out[k] = v
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

var forbiddenExportJSONKeys = map[string]struct{}{
	"password":              {},
	"password_hash":         {},
	"password_hash_enc":     {},
	"encrypted_secret":      {},
	"totp_secret":           {},
	"otpauth_uri":           {},
	"recovery_codes":        {},
	"recovery_code_hash":    {},
	"code_hash":             {},
	"refresh_token":         {},
	"refresh_token_hash":    {},
	"token_hash":            {},
	"user_agent_hash":       {},
	"wrapped_user_dek":      {},
	"wrapped_dek":           {},
	"email_bidx":            {},
	"new_email_bidx":        {},
	"public_key_enc":        {},
	"credential_id":         {},
	"banned_by_admin_id":    {},
	"lifted_by_admin_id":    {},
	"target_gm_user_id":     {},
	"requester_user_id":     {},
	"resolved_by_admin_id":  {},
	"requested_by_actor_id": {},
	"mfa_secret":            {},
	"private_key":           {},
	"signing_key":           {},
	"kek":                   {},
	"dek":                   {},
	"bidx_key":              {},
	"artifact_dek_wrapped":  {},
	"prng_seed":             {},
	"prng_seed_enc":         {},
	"genome_enc":            {},
	"haploid_dna_enc":       {},
	"body_enc":              {},
	"name_enc":              {},
	"note_enc":              {},
	"secret_or_key_enc":     {},
}

// forbiddenRemoteExportJSONKeys supplements [forbiddenExportJSONKeys] with
// third-party user/PII identifiers and raw secret keys that must never appear
// inside federated microservice export sections (GDPR Art. 15(4), Art. 20(4)).
var forbiddenRemoteExportJSONKeys = map[string]struct{}{
	"email":                     {},
	"display_name":              {},
	"author_email":              {},
	"sender_email":              {},
	"recipient_email":           {},
	"counterparty_email":        {},
	"counterparty_display_name": {},
	"counterparty_note":         {},
	"other_user_email":          {},
	"other_user_display_name":   {},
	"third_party_email":         {},
	"third_party_display_name":  {},
	"mother_owner_user_id":      {},
	"father_owner_user_id":      {},
	"from_user_id":              {},
	"to_user_id":                {},
	"initiator_user_id":         {},
	"reverted_by_gm_id":         {},
	"author_user_id":            {},
	"published_by_user_id":      {},
	"password_salt":             {},
	"argon2_hash":               {},
	"jwt_token":                 {},
	"access_token":              {},
	"private_key_pem":           {},
	"signing_key_pem":           {},
}

func validateRemoteSectionsZeroSecretsAndThirdPartyPII(sections []UserDataExportSection, subjectID uuid.UserID) error {
	subjectStr := subjectID.String()
	for _, sec := range sections {
		trimmed := strings.TrimSpace(string(sec.Payload))
		if trimmed == "" || trimmed == "null" {
			continue
		}
		var parsed any
		if err := json.Unmarshal(sec.Payload, &parsed); err != nil {
			return fmt.Errorf("%w: federated collector %q produced invalid JSON", domain.ErrFailedPrecondition, sec.ContextName)
		}
		if err := walkRemoteExportJSONNode(sec.ContextName, parsed, subjectStr); err != nil {
			return err
		}
	}
	return nil
}

func walkRemoteExportJSONNode(ctxName string, node any, subjectStr string) error {
	switch v := node.(type) {
	case map[string]any:
		for k, val := range v {
			lower := strings.ToLower(strings.TrimSpace(k))
			if _, forbidden := forbiddenExportJSONKeys[lower]; forbidden {
				return fmt.Errorf("%w: federated collector %q exposed forbidden field %q", domain.ErrAuditPIIDetected, ctxName, k)
			}
			if _, forbiddenRemote := forbiddenRemoteExportJSONKeys[lower]; forbiddenRemote {
				return fmt.Errorf("%w: federated collector %q exposed forbidden third-party/secret field %q", domain.ErrAuditPIIDetected, ctxName, k)
			}
			if lower == "user_id" {
				if uid, ok := val.(string); ok && strings.TrimSpace(uid) != "" && uid != subjectStr {
					return fmt.Errorf("%w: federated collector %q emitted mismatched third-party user_id", domain.ErrAuditPIIDetected, ctxName)
				}
			}
			if err := walkRemoteExportJSONNode(ctxName, val, subjectStr); err != nil {
				return err
			}
		}
	case []any:
		for _, elem := range v {
			if err := walkRemoteExportJSONNode(ctxName, elem, subjectStr); err != nil {
				return err
			}
		}
	case string:
		if hasForbiddenSecretPrefix(v) {
			return fmt.Errorf("%w: federated collector %q exposed raw secret or ciphertext material", domain.ErrAuditPIIDetected, ctxName)
		}
	}
	return nil
}

func validateExportPayloadZeroSecrets(payload []byte) error {
	var parsed any
	if err := json.Unmarshal(payload, &parsed); err != nil {
		return fmt.Errorf("validate export JSON payload: %w", err)
	}
	return walkExportJSONNode(parsed)
}

func walkExportJSONNode(node any) error {
	switch v := node.(type) {
	case map[string]any:
		for k, val := range v {
			lower := strings.ToLower(strings.TrimSpace(k))
			if _, forbidden := forbiddenExportJSONKeys[lower]; forbidden {
				return fmt.Errorf("%w: export payload contains forbidden field %q", domain.ErrAuditPIIDetected, k)
			}
			if err := walkExportJSONNode(val); err != nil {
				return err
			}
		}
	case []any:
		for _, elem := range v {
			if err := walkExportJSONNode(elem); err != nil {
				return err
			}
		}
	case string:
		if hasForbiddenSecretPrefix(v) {
			return fmt.Errorf("%w: export payload appears to contain a raw credential or ciphertext secret", domain.ErrAuditPIIDetected)
		}
	}
	return nil
}

func hasForbiddenSecretPrefix(v string) bool {
	return strings.HasPrefix(v, "$argon2") ||
		strings.HasPrefix(v, "$2a$") ||
		strings.HasPrefix(v, "$2b$") ||
		strings.HasPrefix(v, "otpauth://") ||
		strings.HasPrefix(v, "ppenc1:") ||
		strings.HasPrefix(v, "ppenc-stream1:") ||
		strings.HasPrefix(v, "-----BEGIN ")
}
