// SPDX-License-Identifier: BSD-3-Clause

package service

import (
	"context"
	"crypto/sha512"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	commonv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/common/v1"
	useradminv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/useradmin/v1"
	"github.com/ladrost/princesspink/libs/uuid"
	uacrypto "github.com/ladrost/princesspink/services/user-admin/internal/crypto"
	"github.com/ladrost/princesspink/services/user-admin/internal/domain"
	"github.com/ladrost/princesspink/services/user-admin/internal/repository"
)

// RestrictProcessingInput carries parameters for [GdprService.RestrictProcessing].
type RestrictProcessingInput struct {
	// Actor identifies the authenticated caller initiating Art. 18 restriction.
	Actor Actor

	// Ground identifies the statutory Art. 18(1) processing restriction basis.
	Ground domain.ProcessingRestrictionGround

	// Statement holds an optional requester explanation (<= 1000 chars) sealed
	// via per-user user_pii_dek.
	Statement string
}

// RestrictProcessingOutput confirms activation of RESTRICTED status,
// revocation of FULL sessions, and pausing of active GM Groups.
type RestrictProcessingOutput struct {
	// Request is the persisted RESTRICTION GdprRequest record.
	Request domain.GdprRequest

	// AccountStatus is RESTRICTED.
	AccountStatus domain.AccountStatus

	// PausedGroupIDs lists managed Groups transitioned to PAUSED_NO_GM.
	PausedGroupIDs []uuid.GroupID

	// RevokedSessionCount is the number of active FULL sessions revoked.
	RevokedSessionCount int32

	// ServiceVersion is the embedded user-admin SemVer string.
	ServiceVersion string
}

// LiftProcessingRestrictionInput carries parameters for
// [GdprService.LiftProcessingRestriction].
type LiftProcessingRestrictionInput struct {
	// Actor identifies the restricted user (self-lift) or an MFA-verified SYSTEM_ADMIN.
	Actor Actor

	// TargetUserID identifies the restricted account when lifted by an administrator.
	TargetUserID *uuid.UserID

	// PriorNoticeRationale records mandatory non-PII Art. 18(3) prior user notice
	// when lifted by an administrator.
	PriorNoticeRationale string
}

// LiftProcessingRestrictionOutput confirms restoration of ACTIVE status.
type LiftProcessingRestrictionOutput struct {
	// UserID identifies the account whose restriction was lifted.
	UserID uuid.UserID

	// AccountStatus is ACTIVE.
	AccountStatus domain.AccountStatus

	// Request holds the resolved RESTRICTION DSR if one was open.
	Request *domain.GdprRequest

	// LiftedAt is the UTC timestamp when restriction ended.
	LiftedAt time.Time

	// ServiceVersion is the embedded user-admin SemVer string.
	ServiceVersion string
}

// SubmitProcessingObjectionInput carries parameters for
// [GdprService.SubmitProcessingObjection].
type SubmitProcessingObjectionInput struct {
	// Actor identifies the authenticated caller submitting an Art. 21 objection.
	Actor Actor

	// Scope selects the contested Art. 6(1)(f) legitimate-interest category.
	Scope domain.ObjectionScope

	// Statement describes the user's particular-situation grounds (1..2000 chars).
	Statement string

	// RequestInterimRestriction activates Art. 18(1)(d) restriction while reviewed.
	RequestInterimRestriction bool
}

// SubmitProcessingObjectionOutput returns the tracked OBJECTION DSR.
type SubmitProcessingObjectionOutput struct {
	// Request is the newly opened OBJECTION DSR with 30-day statutory deadline.
	Request domain.GdprRequest

	// AccountStatus reflects RESTRICTED if interim restriction was activated.
	AccountStatus domain.AccountStatus

	// ServiceVersion is the embedded user-admin SemVer string.
	ServiceVersion string
}

// RequestRectificationReviewInput carries parameters for
// [GdprService.RequestRectificationReview].
type RequestRectificationReviewInput struct {
	// Actor identifies the authenticated caller contesting a governance record.
	Actor Actor

	// ContestedField identifies the non-PII record category contested (e.g. "user_bans").
	ContestedField string

	// Statement describes the requested correction (1..2000 chars).
	Statement string

	// RequestInterimRestriction activates Art. 18(1)(a) restriction while reviewed.
	RequestInterimRestriction bool
}

// RequestRectificationReviewOutput returns the tracked RECTIFICATION DSR.
type RequestRectificationReviewOutput struct {
	// Request is the newly opened RECTIFICATION DSR.
	Request domain.GdprRequest

	// AccountStatus reflects RESTRICTED if interim restriction was activated.
	AccountStatus domain.AccountStatus

	// ServiceVersion is the embedded user-admin SemVer string.
	ServiceVersion string
}

// ListGdprRequestsInput carries parameters for [GdprService.ListGdprRequests].
type ListGdprRequestsInput struct {
	// Actor identifies the authenticated data subject.
	Actor Actor

	// RequestTypeFilter optionally filters by statutory request type.
	RequestTypeFilter *domain.GdprRequestType

	// StatusFilter optionally filters by workflow status.
	StatusFilter *domain.GdprRequestStatus

	// Cursor optionally continues UUIDv7 descending pagination.
	Cursor *uuid.UUID

	// Limit caps page size (defaults to 25, max 100).
	Limit int32
}

// GdprRequestListOutput returns a cursor-paginated page of DSR records.
type GdprRequestListOutput struct {
	// Requests holds matching DSRs ordered newest first.
	Requests []domain.GdprRequest

	// NextCursor identifies the last returned DSR when HasMore is true.
	NextCursor *uuid.UUID

	// HasMore indicates whether additional matching DSRs exist.
	HasMore bool

	// ServiceVersion is the embedded user-admin SemVer string.
	ServiceVersion string
}

// GetGdprRequestInput carries parameters for [GdprService.GetGdprRequest].
type GetGdprRequestInput struct {
	// Actor identifies the owning data subject or an MFA-verified SYSTEM_ADMIN.
	Actor Actor

	// RequestID identifies the GdprRequest to inspect.
	RequestID uuid.UUID
}

// GetGdprRequestOutput returns a single DSR and optional export metadata.
type GetGdprRequestOutput struct {
	// Request holds the requested GdprRequest including Art. 19 recipient acks.
	Request domain.GdprRequest

	// ExportArtifact is populated when Request.Type is ACCESS_EXPORT.
	ExportArtifact *domain.GdprExportArtifact

	// EvaluatedAt is the UTC evaluation timestamp used to assess export availability.
	EvaluatedAt time.Time

	// ServiceVersion is the embedded user-admin SemVer string.
	ServiceVersion string
}

// AdminListGdprRequestsInput carries parameters for [GdprService.AdminListGdprRequests].
type AdminListGdprRequestsInput struct {
	// Actor identifies the MFA-verified ACTIVE SYSTEM_ADMIN in FULL scope.
	Actor Actor

	// TargetUserID optionally scopes the queue to one user UUIDv7.
	TargetUserID *uuid.UserID

	// RequestTypeFilter optionally filters by statutory DSR type.
	RequestTypeFilter *domain.GdprRequestType

	// StatusFilter optionally filters by DSR status.
	StatusFilter *domain.GdprRequestStatus

	// OverdueOnly restricts results to open DSRs past their effective deadline.
	OverdueOnly bool

	// Cursor optionally continues UUIDv7 descending pagination.
	Cursor *uuid.UUID

	// Limit caps page size (defaults to 25, max 100).
	Limit int32
}

// AdminExtendGdprDeadlineInput carries parameters for
// [GdprService.AdminExtendGdprDeadline].
type AdminExtendGdprDeadlineInput struct {
	// Actor identifies the SYSTEM_ADMIN with fresh <= 5 min MFA step-up.
	Actor Actor

	// RequestID identifies the open DSR to extend.
	RequestID uuid.UUID

	// ExtendedDueAt specifies the new Art. 12(3) UTC deadline (<= requested_at + 90d).
	ExtendedDueAt time.Time

	// Rationale records the mandatory non-PII Art. 12(3) delay explanation.
	Rationale string
}

// AdminExtendGdprDeadlineOutput returns the DSR updated with ExtendedDueAt.
type AdminExtendGdprDeadlineOutput struct {
	// Request is the updated GdprRequest.
	Request domain.GdprRequest

	// ServiceVersion is the embedded user-admin SemVer string.
	ServiceVersion string
}

// AdminResolveGdprRequestInput carries parameters for
// [GdprService.AdminResolveGdprRequest].
type AdminResolveGdprRequestInput struct {
	// Actor identifies the SYSTEM_ADMIN with fresh <= 5 min MFA step-up.
	Actor Actor

	// RequestID identifies the open DSR being resolved.
	RequestID uuid.UUID

	// ResolutionStatus selects COMPLETED, REJECTED, or PARTIALLY_RETAINED_LEGAL_HOLD.
	ResolutionStatus domain.GdprRequestStatus

	// LegalHoldBasis specifies the statutory Art. 17(3) exception when holding or rejecting.
	LegalHoldBasis *domain.LegalHoldBasis

	// RetentionExpiresAt specifies the bounded Art. 17(3)(e) user_bans hold expiry.
	RetentionExpiresAt *time.Time

	// Rationale records the mandatory non-PII audit rationale.
	Rationale string
}

// AdminResolveGdprRequestOutput returns the resolved terminal DSR.
type AdminResolveGdprRequestOutput struct {
	// Request is the updated terminal GdprRequest.
	Request domain.GdprRequest

	// ServiceVersion is the embedded user-admin SemVer string.
	ServiceVersion string
}

// AdminFulfillBannedUserDsrInput carries parameters for
// [GdprService.AdminFulfillBannedUserDsr].
type AdminFulfillBannedUserDsrInput struct {
	// Actor identifies the SYSTEM_ADMIN with fresh <= 5 min MFA step-up.
	Actor Actor

	// TargetUserID identifies the BANNED account whose offline DSR is fulfilled.
	TargetUserID uuid.UserID

	// RequestType selects ACCESS_EXPORT, RECTIFICATION, ERASURE, RESTRICTION, or OBJECTION.
	RequestType domain.GdprRequestType

	// VerificationReference records a non-PII offline identity verification ticket ID
	// (hashed via SHA-384 before audit storage).
	VerificationReference string

	// LegalHoldBasis optionally records ART_17_3_E_ABUSE_PREVENTION on BANNED-user erasure.
	LegalHoldBasis *domain.LegalHoldBasis

	// RetentionExpiresAt optionally overrides the bounded user_bans retention expiry.
	RetentionExpiresAt *time.Time

	// Rationale records the mandatory non-PII audit rationale.
	Rationale string
}

// AdminFulfillBannedUserDsrOutput returns the fulfilled DSR, account status, and
// optional ACCESS_EXPORT artifact metadata.
type AdminFulfillBannedUserDsrOutput struct {
	// Request is the created and fulfilled GdprRequest.
	Request domain.GdprRequest

	// AccountStatus is the resulting account status (DELETED after erasure; BANNED otherwise).
	AccountStatus domain.AccountStatus

	// ExportArtifact is populated when RequestType is ACCESS_EXPORT.
	ExportArtifact *domain.GdprExportArtifact

	// EvaluatedAt is the UTC evaluation timestamp used to assess export availability.
	EvaluatedAt time.Time

	// ServiceVersion is the embedded user-admin SemVer string.
	ServiceVersion string
}

// RestrictProcessing transitions an eligible user to RESTRICTED under GDPR
// Art. 18, revokes active FULL sessions (confining access to PRIVACY_ONLY),
// pauses GM-managed Groups to PAUSED_NO_GM, records a tracked RESTRICTION DSR,
// and emits user.gdpr.processing_restricted (ADR-0025).
func (s *GdprService) RestrictProcessing(ctx context.Context, in RestrictProcessingInput) (RestrictProcessingOutput, error) {
	ctx, corrID := resolveCorrelationID(ctx, in.Actor.CorrelationID)
	now := s.now()

	if !in.Ground.IsValid() {
		return RestrictProcessingOutput{}, fmt.Errorf("%w: invalid Art. 18 processing restriction ground %q", domain.ErrInvalidArgument, in.Ground)
	}
	cleanStmt, err := domain.ValidateBoundedSafeText("statement", in.Statement, domain.MaxGdprRestrictionStatementLength, true)
	if err != nil {
		return RestrictProcessingOutput{}, err
	}
	if s.groups == nil {
		return RestrictProcessingOutput{}, fmt.Errorf("%w: group repository is not initialized", domain.ErrFailedPrecondition)
	}

	actorUser, _, err := s.loadGdprActor(ctx, s.readDB, in.Actor, now)
	if err != nil {
		return RestrictProcessingOutput{}, err
	}
	if actorUser.Role == domain.RoleSystemAdmin {
		return RestrictProcessingOutput{}, fmt.Errorf("%w: SYSTEM_ADMIN account cannot self-restrict controller duties; reassign administration first", domain.ErrFailedPrecondition)
	}

	requestID, err := uuid.NewV7()
	if err != nil {
		return RestrictProcessingOutput{}, fmt.Errorf("generate gdpr_requests UUIDv7: %w", err)
	}

	var (
		persistedReq        repository.StoredGdprRequest
		pausedGroupIDs      []uuid.GroupID
		revokedSessionCount int32
		revokedFull         bool
	)
	err = runTx(ctx, s.tx, func(txCtx context.Context, tx repository.DBTX) error {
		lockedUser, lockErr := s.users.GetUserByIDForUpdate(txCtx, tx, actorUser.ID)
		if lockErr != nil {
			return lockErr
		}
		if lockedUser.Status == domain.AccountStatusDeleted {
			return fmt.Errorf("%w: deleted account cannot be restricted", domain.ErrUserDeletedImmutable)
		}
		if lockedUser.Status == domain.AccountStatusRestricted {
			return fmt.Errorf("%w: processing restriction is already active", domain.ErrConflict)
		}
		if lockedUser.Status != domain.AccountStatusActive && lockedUser.Status != domain.AccountStatusLocked {
			return fmt.Errorf("%w: account in %s status cannot enter processing restriction", domain.ErrFailedPrecondition, lockedUser.Status)
		}

		openRestr, openErr := s.gdpr.HasOpenGdprRequest(txCtx, tx, lockedUser.ID, domain.GdprRequestTypeRestriction)
		if openErr != nil {
			return openErr
		}
		if openRestr {
			return fmt.Errorf("%w: an open RESTRICTION request already exists for user", domain.ErrConflict)
		}

		stmtEnc, encErr := s.sealUserGdprStatement(txCtx, tx, lockedUser.ID, requestID, cleanStmt)
		if encErr != nil {
			return encErr
		}

		userTr, stErr := s.users.SetAccountGDPRStatus(
			txCtx,
			tx,
			lockedUser.ID,
			[]domain.AccountStatus{domain.AccountStatusActive, domain.AccountStatusLocked},
			domain.AccountStatusRestricted,
			now,
		)
		if stErr != nil {
			return stErr
		}

		var revErr error
		pausedGroupIDs, revokedSessionCount, revokedFull, revErr = s.revokeFullSessionsAndPauseGroupsTx(
			txCtx,
			tx,
			lockedUser,
			lockedUser.ID,
			lockedUser.Role,
			"GDPR_PROCESSING_RESTRICTED",
			useradminv1.SessionRevocationReason_SESSION_REVOCATION_REASON_GDPR_RESTRICTED,
			useradminv1.SessionEndReason_SESSION_END_REASON_GDPR_RESTRICTED,
			corrID,
			now,
		)
		if revErr != nil {
			return revErr
		}

		dueAt := now.Add(gdprRequestDueDuration)
		createdReq, createErr := s.gdpr.CreateGdprRequest(txCtx, tx, repository.StoredGdprRequest{
			ID:                 requestID,
			UserID:             lockedUser.ID,
			Type:               domain.GdprRequestTypeRestriction,
			Status:             domain.GdprRequestStatusInProgress,
			GroundsCode:        in.Ground.String(),
			UserStatementEnc:   stmtEnc,
			RequestedByActorID: lockedUser.ID,
			RequestedAt:        now,
			DueAt:              dueAt,
			UpdatedAt:          now,
		})
		if createErr != nil {
			return createErr
		}
		persistedReq = createdReq

		actorRole := lockedUser.Role
		userUUID := lockedUser.ID.UUID()
		if auditErr := recordAudit(txCtx, s.audit, tx, domain.AuditEntry{
			ActorUserID:    &lockedUser.ID,
			ActorRole:      &actorRole,
			Action:         "USER_GDPR_PROCESSING_RESTRICTED",
			TargetType:     "user",
			TargetID:       &userUUID,
			CorrelationID:  corrID,
			ServiceVersion: s.version,
			OldState:       userTr.Old.ToAuditMap(),
			NewState:       userTr.New.ToAuditMap(),
			Metadata: map[string]any{
				"request_id":         requestID.String(),
				"request_type":       domain.GdprRequestTypeRestriction.String(),
				"restriction_ground": in.Ground.String(),
				"paused_group_count": len(pausedGroupIDs),
			},
		}); auditErr != nil {
			return auditErr
		}

		pausedProto := make([]*commonv1.Uuid, 0, len(pausedGroupIDs))
		for _, gid := range pausedGroupIDs {
			pausedProto = append(pausedProto, &commonv1.Uuid{Value: gid.String()})
		}
		return enqueueDomainEvent(txCtx, s.outbox, tx, SubjectUserGdprProcessingRestricted, s.version, corrID, now, &useradminv1.UserGdprProcessingRestrictedEvent{
			RequestId:      &commonv1.Uuid{Value: requestID.String()},
			UserId:         &commonv1.Uuid{Value: lockedUser.ID.String()},
			Ground:         domainProcessingRestrictionGroundToProto(in.Ground),
			PausedGroupIds: pausedProto,
			RestrictedAt:   timestamppb.New(now),
		})
	})
	if err != nil {
		return RestrictProcessingOutput{}, err
	}

	if revokedFull {
		s.refreshPresenceBestEffort(ctx, now, actorUser.Role)
	}
	s.recordSLAMetric(ctx, domain.GdprRequestTypeRestriction, persistedReq.Status)

	domReq, err := s.toDomainGdprRequest(ctx, s.readDB, persistedReq)
	if err != nil {
		return RestrictProcessingOutput{}, err
	}

	return RestrictProcessingOutput{
		Request:             domReq,
		AccountStatus:       domain.AccountStatusRestricted,
		PausedGroupIDs:      pausedGroupIDs,
		RevokedSessionCount: revokedSessionCount,
		ServiceVersion:      s.version,
	}, nil
}

// LiftProcessingRestriction restores ACTIVE status after an Art. 18
// restriction, either via data-subject self-lift or MFA-verified SYSTEM_ADMIN
// lift with mandatory Art. 18(3) prior notice rationale, resolving any open
// RESTRICTION DSR and emitting user.gdpr.processing_restriction_lifted (ADR-0025).
func (s *GdprService) LiftProcessingRestriction(ctx context.Context, in LiftProcessingRestrictionInput) (LiftProcessingRestrictionOutput, error) {
	ctx, corrID := resolveCorrelationID(ctx, in.Actor.CorrelationID)
	now := s.now()

	if in.TargetUserID != nil && in.TargetUserID.IsNil() {
		return LiftProcessingRestrictionOutput{}, fmt.Errorf("%w: target_user_id must not be nil", domain.ErrInvalidArgument)
	}

	actorUser, actorSess, err := s.loadGdprActor(ctx, s.readDB, in.Actor, now)
	if err != nil {
		return LiftProcessingRestrictionOutput{}, err
	}

	targetID := actorUser.ID
	if in.TargetUserID != nil {
		targetID = *in.TargetUserID
	}

	controllerInitiated := targetID != actorUser.ID
	var cleanRationale string
	if controllerInitiated {
		if adminErr := s.requireAdminFreshStepUp(actorUser, actorSess, in.Actor, now); adminErr != nil {
			return LiftProcessingRestrictionOutput{}, adminErr
		}
		var valErr error
		cleanRationale, valErr = domain.ValidateRequiredSafeText("prior_notice_rationale", in.PriorNoticeRationale, 1, domain.MaxGdprRationaleLength)
		if valErr != nil {
			return LiftProcessingRestrictionOutput{}, valErr
		}
	} else {
		var valErr error
		cleanRationale, valErr = domain.ValidateBoundedSafeText("prior_notice_rationale", in.PriorNoticeRationale, domain.MaxGdprRationaleLength, true)
		if valErr != nil {
			return LiftProcessingRestrictionOutput{}, valErr
		}
		if cleanRationale == "" {
			cleanRationale = "DATA_SUBJECT_SELF_LIFT"
		}
	}

	var updatedReq *repository.StoredGdprRequest
	err = runTx(ctx, s.tx, func(txCtx context.Context, tx repository.DBTX) error {
		lockedTarget, lockErr := s.users.GetUserByIDForUpdate(txCtx, tx, targetID)
		if lockErr != nil {
			return lockErr
		}
		if lockedTarget.Status != domain.AccountStatusRestricted {
			return fmt.Errorf("%w: account is in %s status, expected RESTRICTED", domain.ErrFailedPrecondition, lockedTarget.Status)
		}

		userTr, stErr := s.users.SetAccountGDPRStatus(
			txCtx,
			tx,
			lockedTarget.ID,
			[]domain.AccountStatus{domain.AccountStatusRestricted},
			domain.AccountStatusActive,
			now,
		)
		if stErr != nil {
			return stErr
		}

		openReq, reqErr := s.gdpr.GetOpenGdprRequestByUserAndTypeForUpdate(txCtx, tx, lockedTarget.ID, domain.GdprRequestTypeRestriction)
		if reqErr == nil {
			openReq.Status = domain.GdprRequestStatusCompleted
			openReq.ResolutionReason = cleanRationale
			openReq.CompletedAt = &now
			openReq.UpdatedAt = now
			if controllerInitiated {
				adminID := actorUser.ID
				openReq.ResolvedByAdminID = &adminID
			}
			savedReq, updErr := s.gdpr.UpdateGdprRequest(txCtx, tx, openReq)
			if updErr != nil {
				return updErr
			}
			updatedReq = &savedReq
		} else if !errors.Is(reqErr, domain.ErrNotFound) {
			return reqErr
		}

		actorRole := actorUser.Role
		targetUUID := lockedTarget.ID.UUID()
		meta := map[string]any{
			"controller_initiated":  controllerInitiated,
			"prior_notice_recorded": controllerInitiated,
			"reason_code":           "GDPR_RESTRICTION_LIFTED",
		}
		if updatedReq != nil {
			meta["request_id"] = updatedReq.ID.String()
		}

		if auditErr := recordAudit(txCtx, s.audit, tx, domain.AuditEntry{
			ActorUserID:    &actorUser.ID,
			ActorRole:      &actorRole,
			Action:         "USER_GDPR_PROCESSING_RESTRICTION_LIFTED",
			TargetType:     "user",
			TargetID:       &targetUUID,
			CorrelationID:  corrID,
			ServiceVersion: s.version,
			OldState:       userTr.Old.ToAuditMap(),
			NewState:       userTr.New.ToAuditMap(),
			Metadata:       meta,
		}); auditErr != nil {
			return auditErr
		}

		var protoReqID *commonv1.Uuid
		if updatedReq != nil {
			protoReqID = &commonv1.Uuid{Value: updatedReq.ID.String()}
		}
		return enqueueDomainEvent(txCtx, s.outbox, tx, SubjectUserGdprProcessingRestrictionLifted, s.version, corrID, now, &useradminv1.UserGdprProcessingRestrictionLiftedEvent{
			UserId:          &commonv1.Uuid{Value: lockedTarget.ID.String()},
			RequestId:       protoReqID,
			LiftedByActorId: &commonv1.Uuid{Value: actorUser.ID.String()},
			LiftedAt:        timestamppb.New(now),
		})
	})
	if err != nil {
		return LiftProcessingRestrictionOutput{}, err
	}

	var domReq *domain.GdprRequest
	if updatedReq != nil {
		s.recordSLAMetric(ctx, domain.GdprRequestTypeRestriction, updatedReq.Status)
		d, convErr := s.toDomainGdprRequest(ctx, s.readDB, *updatedReq)
		if convErr != nil {
			return LiftProcessingRestrictionOutput{}, convErr
		}
		domReq = &d
	}

	return LiftProcessingRestrictionOutput{
		UserID:         targetID,
		AccountStatus:  domain.AccountStatusActive,
		Request:        domReq,
		LiftedAt:       now,
		ServiceVersion: s.version,
	}, nil
}

// SubmitProcessingObjection records a GDPR Art. 21 Right-to-Object DSR with a
// 30-day Art. 12(3) SLA, optionally activating interim Art. 18(1)(d)
// processing restriction while reviewed, and emits user.gdpr.objection.submitted
// (ADR-0025).
func (s *GdprService) SubmitProcessingObjection(ctx context.Context, in SubmitProcessingObjectionInput) (SubmitProcessingObjectionOutput, error) {
	ctx, corrID := resolveCorrelationID(ctx, in.Actor.CorrelationID)
	now := s.now()

	if !in.Scope.IsValid() {
		return SubmitProcessingObjectionOutput{}, fmt.Errorf("%w: invalid Art. 21 objection_scope %q", domain.ErrInvalidArgument, in.Scope)
	}
	domReq, resultingStatus, err := s.openUserStatementDsr(ctx, openUserStatementDsrParams{
		actor:                     in.Actor,
		reqType:                   domain.GdprRequestTypeObjection,
		groundsCode:               in.Scope.String(),
		statement:                 in.Statement,
		requestInterimRestriction: in.RequestInterimRestriction,
		interimGround:             domain.ProcessingRestrictionGroundPendingObjectionVerification,
		auditAction:               "USER_GDPR_OBJECTION_SUBMITTED",
		groundsMetaKey:            "objection_scope",
		objectionScope:            &in.Scope,
		corrID:                    corrID,
		now:                       now,
	})
	if err != nil {
		return SubmitProcessingObjectionOutput{}, err
	}

	return SubmitProcessingObjectionOutput{
		Request:        domReq,
		AccountStatus:  resultingStatus,
		ServiceVersion: s.version,
	}, nil
}

// RequestRectificationReview opens a tracked GDPR Art. 16 contested
// governance-record review DSR with optional interim Art. 18(1)(a) processing
// restriction while accuracy is verified (ADR-0025).
func (s *GdprService) RequestRectificationReview(ctx context.Context, in RequestRectificationReviewInput) (RequestRectificationReviewOutput, error) {
	ctx, corrID := resolveCorrelationID(ctx, in.Actor.CorrelationID)
	now := s.now()

	cleanField, err := domain.ValidateContestedField(in.ContestedField)
	if err != nil {
		return RequestRectificationReviewOutput{}, err
	}
	domReq, resultingStatus, err := s.openUserStatementDsr(ctx, openUserStatementDsrParams{
		actor:                     in.Actor,
		reqType:                   domain.GdprRequestTypeRectification,
		groundsCode:               cleanField,
		statement:                 in.Statement,
		requestInterimRestriction: in.RequestInterimRestriction,
		interimGround:             domain.ProcessingRestrictionGroundAccuracyContested,
		auditAction:               "USER_GDPR_RECTIFICATION_REVIEW_REQUESTED",
		groundsMetaKey:            "contested_field",
		corrID:                    corrID,
		now:                       now,
	})
	if err != nil {
		return RequestRectificationReviewOutput{}, err
	}

	return RequestRectificationReviewOutput{
		Request:        domReq,
		AccountStatus:  resultingStatus,
		ServiceVersion: s.version,
	}, nil
}

type openUserStatementDsrParams struct {
	actor                     Actor
	reqType                   domain.GdprRequestType
	groundsCode               string
	statement                 string
	requestInterimRestriction bool
	interimGround             domain.ProcessingRestrictionGround
	auditAction               string
	groundsMetaKey            string
	objectionScope            *domain.ObjectionScope
	corrID                    uuid.CorrelationID
	now                       time.Time
}

func (s *GdprService) openUserStatementDsr(ctx context.Context, p openUserStatementDsrParams) (domain.GdprRequest, domain.AccountStatus, error) {
	cleanStmt, err := domain.ValidateRequiredSafeText("statement", p.statement, 1, domain.MaxGdprStatementLength)
	if err != nil {
		return domain.GdprRequest{}, "", err
	}
	if p.requestInterimRestriction && s.groups == nil {
		return domain.GdprRequest{}, "", fmt.Errorf("%w: group repository is not initialized", domain.ErrFailedPrecondition)
	}

	actorUser, _, err := s.loadGdprActor(ctx, s.readDB, p.actor, p.now)
	if err != nil {
		return domain.GdprRequest{}, "", err
	}
	if p.requestInterimRestriction && actorUser.Role == domain.RoleSystemAdmin {
		return domain.GdprRequest{}, "", fmt.Errorf("%w: SYSTEM_ADMIN account cannot apply interim processing restriction to controller duties", domain.ErrFailedPrecondition)
	}

	requestID, err := uuid.NewV7()
	if err != nil {
		return domain.GdprRequest{}, "", fmt.Errorf("generate gdpr_requests UUIDv7: %w", err)
	}
	dueAt := p.now.Add(gdprRequestDueDuration)

	var (
		persistedReq      repository.StoredGdprRequest
		resultingStatus   domain.AccountStatus
		revokedFull       bool
		interimRestricted bool
	)
	err = runTx(ctx, s.tx, func(txCtx context.Context, tx repository.DBTX) error {
		lockedUser, lockErr := s.users.GetUserByIDForUpdate(txCtx, tx, actorUser.ID)
		if lockErr != nil {
			return lockErr
		}
		if lockedUser.Status == domain.AccountStatusDeleted {
			return fmt.Errorf("%w: deleted account cannot submit %s", domain.ErrUserDeletedImmutable, p.reqType)
		}
		resultingStatus = lockedUser.Status

		openExisting, openErr := s.gdpr.HasOpenGdprRequest(txCtx, tx, lockedUser.ID, p.reqType)
		if openErr != nil {
			return openErr
		}
		if openExisting {
			return fmt.Errorf("%w: an open %s request already exists for user", domain.ErrConflict, p.reqType)
		}

		stmtEnc, encErr := s.sealUserGdprStatement(txCtx, tx, lockedUser.ID, requestID, cleanStmt)
		if encErr != nil {
			return encErr
		}

		createdReq, createErr := s.gdpr.CreateGdprRequest(txCtx, tx, repository.StoredGdprRequest{
			ID:                 requestID,
			UserID:             lockedUser.ID,
			Type:               p.reqType,
			Status:             domain.GdprRequestStatusPending,
			GroundsCode:        p.groundsCode,
			UserStatementEnc:   stmtEnc,
			RequestedByActorID: lockedUser.ID,
			RequestedAt:        p.now,
			DueAt:              dueAt,
			UpdatedAt:          p.now,
		})
		if createErr != nil {
			return createErr
		}
		persistedReq = createdReq

		if p.requestInterimRestriction {
			var interimErr error
			_, _, revokedFull, interimRestricted, interimErr = s.applyInterimRestrictionTx(
				txCtx,
				tx,
				lockedUser,
				persistedReq.ID,
				p.interimGround,
				p.corrID,
				p.now,
			)
			if interimErr != nil {
				return interimErr
			}
			resultingStatus = domain.AccountStatusRestricted
		}

		actorRole := lockedUser.Role
		reqID := persistedReq.ID
		if auditErr := recordAudit(txCtx, s.audit, tx, domain.AuditEntry{
			ActorUserID:    &lockedUser.ID,
			ActorRole:      &actorRole,
			Action:         p.auditAction,
			TargetType:     "gdpr_request",
			TargetID:       &reqID,
			CorrelationID:  p.corrID,
			ServiceVersion: s.version,
			NewState: map[string]any{
				"request_type":                p.reqType.String(),
				"status":                      domain.GdprRequestStatusPending.String(),
				p.groundsMetaKey:              p.groundsCode,
				"interim_restriction_applied": interimRestricted,
			},
			Metadata: map[string]any{
				"request_id":     persistedReq.ID.String(),
				p.groundsMetaKey: p.groundsCode,
			},
		}); auditErr != nil {
			return auditErr
		}

		if p.objectionScope != nil {
			return enqueueDomainEvent(txCtx, s.outbox, tx, SubjectUserGdprObjectionSubmitted, s.version, p.corrID, p.now, &useradminv1.UserGdprObjectionSubmittedEvent{
				RequestId:                 &commonv1.Uuid{Value: persistedReq.ID.String()},
				UserId:                    &commonv1.Uuid{Value: lockedUser.ID.String()},
				ObjectionScope:            domainObjectionScopeToProto(*p.objectionScope),
				InterimRestrictionApplied: interimRestricted,
				DueAt:                     timestamppb.New(dueAt),
			})
		}
		return nil
	})
	if err != nil {
		return domain.GdprRequest{}, "", err
	}

	if revokedFull {
		s.refreshPresenceBestEffort(ctx, p.now, actorUser.Role)
	}
	s.recordSLAMetric(ctx, p.reqType, persistedReq.Status)

	domReq, err := s.toDomainGdprRequest(ctx, s.readDB, persistedReq)
	if err != nil {
		return domain.GdprRequest{}, "", err
	}
	return domReq, resultingStatus, nil
}

// ListGdprRequests returns cursor-paginated DSR records belonging to the
// authenticated caller (accessible in both FULL and PRIVACY_ONLY scopes).
func (s *GdprService) ListGdprRequests(ctx context.Context, in ListGdprRequestsInput) (GdprRequestListOutput, error) {
	ctx, _ = resolveCorrelationID(ctx, in.Actor.CorrelationID)
	now := s.now()

	actorUser, _, err := s.loadGdprActor(ctx, s.readDB, in.Actor, now)
	if err != nil {
		return GdprRequestListOutput{}, err
	}
	uid := actorUser.ID
	return s.listGdprRequestsInternal(ctx, repository.GdprRequestFilter{
		UserID:      &uid,
		RequestType: in.RequestTypeFilter,
		Status:      in.StatusFilter,
		Cursor:      in.Cursor,
		Limit:       in.Limit,
		Now:         now,
	})
}

// GetGdprRequest returns a single DSR (including Art. 19 recipient acks and
// optional ACCESS_EXPORT artifact metadata) to the owning user or an MFA-verified
// ACTIVE SYSTEM_ADMIN in FULL scope.
func (s *GdprService) GetGdprRequest(ctx context.Context, in GetGdprRequestInput) (GetGdprRequestOutput, error) {
	ctx, _ = resolveCorrelationID(ctx, in.Actor.CorrelationID)
	now := s.now()

	if in.RequestID.IsNil() {
		return GetGdprRequestOutput{}, fmt.Errorf("%w: request_id must not be nil", domain.ErrInvalidArgument)
	}
	actorUser, actorSess, err := s.loadGdprActor(ctx, s.readDB, in.Actor, now)
	if err != nil {
		return GetGdprRequestOutput{}, err
	}

	req, err := s.gdpr.GetGdprRequestByID(ctx, s.readDB, in.RequestID)
	if err != nil {
		return GetGdprRequestOutput{}, err
	}
	if req.UserID != actorUser.ID {
		if adminErr := s.requireAdminFullRead(actorUser, actorSess); adminErr != nil {
			return GetGdprRequestOutput{}, adminErr
		}
	}

	domReq, err := s.toDomainGdprRequest(ctx, s.readDB, req)
	if err != nil {
		return GetGdprRequestOutput{}, err
	}

	var artifactPtr *domain.GdprExportArtifact
	if req.Type == domain.GdprRequestTypeAccessExport {
		storedArt, artErr := s.gdpr.GetExportArtifactByRequestID(ctx, s.readDB, req.ID)
		if artErr == nil {
			domArt := storedArt.ToDomain()
			artifactPtr = &domArt
		} else if !errors.Is(artErr, domain.ErrNotFound) {
			return GetGdprRequestOutput{}, artErr
		}
	}

	return GetGdprRequestOutput{
		Request:        domReq,
		ExportArtifact: artifactPtr,
		EvaluatedAt:    now,
		ServiceVersion: s.version,
	}, nil
}

// AdminListGdprRequests lists platform GDPR DSRs and Art. 12(3) SLA deadlines
// for MFA-verified ACTIVE SYSTEM_ADMIN oversight on /admin/users/gdpr*.
func (s *GdprService) AdminListGdprRequests(ctx context.Context, in AdminListGdprRequestsInput) (GdprRequestListOutput, error) {
	ctx, _ = resolveCorrelationID(ctx, in.Actor.CorrelationID)
	now := s.now()

	actorUser, actorSess, err := s.loadGdprActor(ctx, s.readDB, in.Actor, now)
	if err != nil {
		return GdprRequestListOutput{}, err
	}
	if adminErr := s.requireAdminFullRead(actorUser, actorSess); adminErr != nil {
		return GdprRequestListOutput{}, adminErr
	}
	return s.listGdprRequestsInternal(ctx, repository.GdprRequestFilter{
		UserID:      in.TargetUserID,
		RequestType: in.RequestTypeFilter,
		Status:      in.StatusFilter,
		OverdueOnly: in.OverdueOnly,
		Cursor:      in.Cursor,
		Limit:       in.Limit,
		Now:         now,
	})
}

// AdminExtendGdprDeadline extends an open DSR's Art. 12(3) statutory deadline
// up to requested_at + 90 days after verifying fresh <= 5 min MFA step-up and
// recording a mandatory non-PII notification rationale (ADR-0025).
func (s *GdprService) AdminExtendGdprDeadline(ctx context.Context, in AdminExtendGdprDeadlineInput) (AdminExtendGdprDeadlineOutput, error) {
	ctx, corrID := resolveCorrelationID(ctx, in.Actor.CorrelationID)
	now := s.now()

	if in.RequestID.IsNil() || in.ExtendedDueAt.IsZero() {
		return AdminExtendGdprDeadlineOutput{}, fmt.Errorf("%w: request_id and extended_due_at are required", domain.ErrInvalidArgument)
	}
	actorUser, cleanRationale, err := s.loadAdminWithFreshStepUpAndRationale(ctx, in.Actor, in.Rationale, now)
	if err != nil {
		return AdminExtendGdprDeadlineOutput{}, err
	}

	newExtended := in.ExtendedDueAt.UTC()
	var persistedReq repository.StoredGdprRequest
	err = runTx(ctx, s.tx, func(txCtx context.Context, tx repository.DBTX) error {
		req, reqErr := s.gdpr.GetGdprRequestByIDForUpdate(txCtx, tx, in.RequestID)
		if reqErr != nil {
			return reqErr
		}
		if !req.Status.IsOpen() {
			return fmt.Errorf("%w: cannot extend deadline of terminal DSR in %s status", domain.ErrFailedPrecondition, req.Status)
		}

		currentEffectiveDue := req.DueAt
		if req.ExtendedDueAt != nil {
			currentEffectiveDue = *req.ExtendedDueAt
		}
		maxAllowedDue := req.RequestedAt.Add(gdprMaxExtendedDuration)
		if !newExtended.After(currentEffectiveDue) {
			return fmt.Errorf("%w: extended_due_at must be strictly after current deadline %s", domain.ErrInvalidArgument, currentEffectiveDue.UTC().Format(time.RFC3339))
		}
		if newExtended.After(maxAllowedDue) {
			return fmt.Errorf("%w: GDPR Art. 12(3) extended_due_at must be <= requested_at + 90 days (%s)", domain.ErrInvalidArgument, maxAllowedDue.UTC().Format(time.RFC3339))
		}

		req.ExtendedDueAt = &newExtended
		req.ResolutionReason = cleanRationale
		req.UpdatedAt = now
		updatedReq, updErr := s.gdpr.UpdateGdprRequest(txCtx, tx, req)
		if updErr != nil {
			return updErr
		}
		persistedReq = updatedReq

		actorRole := actorUser.Role
		reqID := persistedReq.ID
		return recordAudit(txCtx, s.audit, tx, domain.AuditEntry{
			ActorUserID:    &actorUser.ID,
			ActorRole:      &actorRole,
			Action:         "USER_GDPR_DEADLINE_EXTENDED",
			TargetType:     "gdpr_request",
			TargetID:       &reqID,
			CorrelationID:  corrID,
			ServiceVersion: s.version,
			NewState: map[string]any{
				"status":       persistedReq.Status.String(),
				"request_type": persistedReq.Type.String(),
			},
			Metadata: map[string]any{
				"request_id":      persistedReq.ID.String(),
				"user_id":         persistedReq.UserID.String(),
				"extended_due_at": newExtended.Format(time.RFC3339Nano),
				"reason_code":     "ART_12_3_EXTENSION_APPLIED",
			},
		})
	})
	if err != nil {
		return AdminExtendGdprDeadlineOutput{}, err
	}

	s.recordSLAMetric(ctx, persistedReq.Type, persistedReq.Status)

	domReq, err := s.toDomainGdprRequest(ctx, s.readDB, persistedReq)
	if err != nil {
		return AdminExtendGdprDeadlineOutput{}, err
	}

	return AdminExtendGdprDeadlineOutput{
		Request:        domReq,
		ServiceVersion: s.version,
	}, nil
}

// AdminResolveGdprRequest resolves an open Art. 21 objection, Art. 16 contested
// review, Art. 18 restriction, or Art. 17 erasure/legal-hold decision after
// fresh <= 5 min MFA step-up and emits user.gdpr.request.resolved (ADR-0025).
func (s *GdprService) AdminResolveGdprRequest(ctx context.Context, in AdminResolveGdprRequestInput) (AdminResolveGdprRequestOutput, error) {
	ctx, corrID := resolveCorrelationID(ctx, in.Actor.CorrelationID)
	now := s.now()

	if in.RequestID.IsNil() || !in.ResolutionStatus.IsValid() || in.ResolutionStatus.IsOpen() {
		return AdminResolveGdprRequestOutput{}, fmt.Errorf("%w: request_id and terminal resolution_status are required", domain.ErrInvalidArgument)
	}
	if in.ResolutionStatus == domain.GdprRequestStatusCancelled {
		return AdminResolveGdprRequestOutput{}, fmt.Errorf("%w: administrators resolve DSRs as COMPLETED, REJECTED, or PARTIALLY_RETAINED_LEGAL_HOLD", domain.ErrInvalidArgument)
	}
	if in.LegalHoldBasis != nil && !in.LegalHoldBasis.IsValid() {
		return AdminResolveGdprRequestOutput{}, fmt.Errorf("%w: invalid legal_hold_basis", domain.ErrInvalidArgument)
	}
	actorUser, cleanRationale, err := s.loadAdminWithFreshStepUpAndRationale(ctx, in.Actor, in.Rationale, now)
	if err != nil {
		return AdminResolveGdprRequestOutput{}, err
	}

	var (
		persistedReq repository.StoredGdprRequest
		targetRole   domain.Role
	)
	err = runTx(ctx, s.tx, func(txCtx context.Context, tx repository.DBTX) error {
		req, reqErr := s.gdpr.GetGdprRequestByIDForUpdate(txCtx, tx, in.RequestID)
		if reqErr != nil {
			return reqErr
		}
		if !req.Status.IsOpen() {
			return fmt.Errorf("%w: DSR %s is already in terminal status %s", domain.ErrFailedPrecondition, req.ID, req.Status)
		}

		lockedTarget, lockErr := s.users.GetUserByIDForUpdate(txCtx, tx, req.UserID)
		if lockErr != nil {
			return lockErr
		}
		targetRole = lockedTarget.Role

		if in.ResolutionStatus == domain.GdprRequestStatusPartiallyRetainedLegalHold && in.LegalHoldBasis == nil {
			return fmt.Errorf("%w: legal_hold_basis is required for PARTIALLY_RETAINED_LEGAL_HOLD", domain.ErrInvalidArgument)
		}

		adminID := actorUser.ID
		if req.Type == domain.GdprRequestTypeErasure &&
			(in.ResolutionStatus == domain.GdprRequestStatusCompleted || in.ResolutionStatus == domain.GdprRequestStatusPartiallyRetainedLegalHold) {
			doneReq, _, execErr := s.executeErasureTx(
				txCtx,
				tx,
				req,
				lockedTarget,
				&adminID,
				in.LegalHoldBasis,
				in.RetentionExpiresAt,
				cleanRationale,
				corrID,
				now,
			)
			if execErr != nil {
				return execErr
			}
			persistedReq = doneReq
			return enqueueResolvedEventTx(txCtx, s.outbox, tx, s.version, corrID, persistedReq, adminID, now)
		}

		if req.Type == domain.GdprRequestTypeErasure && in.ResolutionStatus == domain.GdprRequestStatusRejected {
			if in.LegalHoldBasis == nil {
				return fmt.Errorf("%w: statutory Art. 17(3) legal_hold_basis is required when rejecting erasure", domain.ErrInvalidArgument)
			}
			if lockedTarget.Status == domain.AccountStatusErasurePending {
				restoreStatus := domain.AccountStatusActive
				if s.governance != nil {
					hasBan, banErr := s.governance.HasActiveBanForUserForUpdate(txCtx, tx, lockedTarget.ID)
					if banErr != nil {
						return banErr
					}
					if hasBan {
						restoreStatus = domain.AccountStatusBanned
					}
				}
				if _, stErr := s.users.SetAccountGDPRStatus(
					txCtx,
					tx,
					lockedTarget.ID,
					[]domain.AccountStatus{domain.AccountStatusErasurePending},
					restoreStatus,
					now,
				); stErr != nil {
					return stErr
				}
			}
		}

		if req.Type == domain.GdprRequestTypeRestriction &&
			in.ResolutionStatus == domain.GdprRequestStatusCompleted &&
			lockedTarget.Status == domain.AccountStatusRestricted {
			if _, stErr := s.users.SetAccountGDPRStatus(
				txCtx,
				tx,
				lockedTarget.ID,
				[]domain.AccountStatus{domain.AccountStatusRestricted},
				domain.AccountStatusActive,
				now,
			); stErr != nil {
				return stErr
			}
			if liftErr := enqueueDomainEvent(txCtx, s.outbox, tx, SubjectUserGdprProcessingRestrictionLifted, s.version, corrID, now, &useradminv1.UserGdprProcessingRestrictionLiftedEvent{
				UserId:          &commonv1.Uuid{Value: lockedTarget.ID.String()},
				RequestId:       &commonv1.Uuid{Value: req.ID.String()},
				LiftedByActorId: &commonv1.Uuid{Value: adminID.String()},
				LiftedAt:        timestamppb.New(now),
			}); liftErr != nil {
				return liftErr
			}
		}

		oldStatus := req.Status
		req.Status = in.ResolutionStatus
		req.LegalHoldBasis = in.LegalHoldBasis
		req.ResolvedByAdminID = &adminID
		req.ResolutionReason = cleanRationale
		req.CompletedAt = &now
		req.UpdatedAt = now
		updatedReq, updErr := s.gdpr.UpdateGdprRequest(txCtx, tx, req)
		if updErr != nil {
			return updErr
		}
		persistedReq = updatedReq

		actorRole := actorUser.Role
		reqID := persistedReq.ID
		legalHoldCode := "NONE"
		if persistedReq.LegalHoldBasis != nil {
			legalHoldCode = persistedReq.LegalHoldBasis.String()
		}
		if auditErr := recordAudit(txCtx, s.audit, tx, domain.AuditEntry{
			ActorUserID:    &actorUser.ID,
			ActorRole:      &actorRole,
			Action:         "USER_GDPR_REQUEST_RESOLVED",
			TargetType:     "gdpr_request",
			TargetID:       &reqID,
			CorrelationID:  corrID,
			ServiceVersion: s.version,
			OldState: map[string]any{
				"request_type": persistedReq.Type.String(),
				"status":       oldStatus.String(),
			},
			NewState: map[string]any{
				"request_type":     persistedReq.Type.String(),
				"status":           persistedReq.Status.String(),
				"legal_hold_basis": legalHoldCode,
			},
			Metadata: map[string]any{
				"request_id":       persistedReq.ID.String(),
				"user_id":          persistedReq.UserID.String(),
				"legal_hold_basis": legalHoldCode,
			},
		}); auditErr != nil {
			return auditErr
		}

		return enqueueResolvedEventTx(txCtx, s.outbox, tx, s.version, corrID, persistedReq, adminID, now)
	})
	if err != nil {
		return AdminResolveGdprRequestOutput{}, err
	}

	if persistedReq.Type == domain.GdprRequestTypeErasure && persistedReq.Status != domain.GdprRequestStatusRejected {
		s.refreshPresenceBestEffort(ctx, now, targetRole)
	}
	s.recordSLAMetric(ctx, persistedReq.Type, persistedReq.Status)

	domReq, err := s.toDomainGdprRequest(ctx, s.readDB, persistedReq)
	if err != nil {
		return AdminResolveGdprRequestOutput{}, err
	}

	return AdminResolveGdprRequestOutput{
		Request:        domReq,
		ServiceVersion: s.version,
	}, nil
}

// AdminFulfillBannedUserDsr opens and fulfills a verified offline GDPR Chapter
// III DSR on behalf of a BANNED account after fresh <= 5 min MFA step-up,
// executing full crypto-shredding + bounded Art. 17(3)(e) user_bans retention
// for ERASURE or generating encrypted export artifacts for ACCESS_EXPORT
// without requiring login access for the banned subject (ADR-0025).
func (s *GdprService) AdminFulfillBannedUserDsr(ctx context.Context, in AdminFulfillBannedUserDsrInput) (AdminFulfillBannedUserDsrOutput, error) {
	ctx, corrID := resolveCorrelationID(ctx, in.Actor.CorrelationID)
	now := s.now()

	if in.TargetUserID.IsNil() || !in.RequestType.IsValid() {
		return AdminFulfillBannedUserDsrOutput{}, fmt.Errorf("%w: target_user_id and request_type are required", domain.ErrInvalidArgument)
	}
	cleanVerRef, err := domain.ValidateRequiredSafeText("verification_reference", in.VerificationReference, 1, domain.MaxVerificationReferenceLength)
	if err != nil {
		return AdminFulfillBannedUserDsrOutput{}, err
	}
	if in.LegalHoldBasis != nil && !in.LegalHoldBasis.IsValid() {
		return AdminFulfillBannedUserDsrOutput{}, fmt.Errorf("%w: invalid legal_hold_basis", domain.ErrInvalidArgument)
	}
	actorUser, cleanRationale, err := s.loadAdminWithFreshStepUpAndRationale(ctx, in.Actor, in.Rationale, now)
	if err != nil {
		return AdminFulfillBannedUserDsrOutput{}, err
	}

	targetSnapshot, err := s.users.GetUserByID(ctx, s.readDB, in.TargetUserID)
	if err != nil {
		return AdminFulfillBannedUserDsrOutput{}, err
	}
	if targetSnapshot.Status != domain.AccountStatusBanned {
		return AdminFulfillBannedUserDsrOutput{}, fmt.Errorf("%w: AdminFulfillBannedUserDsr targets strictly BANNED accounts (got %s)", domain.ErrFailedPrecondition, targetSnapshot.Status)
	}

	var remoteSections []UserDataExportSection
	if in.RequestType == domain.GdprRequestTypeAccessExport {
		remoteSections, err = s.collectFederatedSections(ctx, UserDataExportContextRequest{
			UserID:        targetSnapshot.ID,
			Role:          targetSnapshot.Role,
			CorrelationID: corrID,
		})
		if err != nil {
			return AdminFulfillBannedUserDsrOutput{}, err
		}
	}

	verRefDigest := sha512.Sum384([]byte(cleanVerRef))
	verRefSHA384 := hex.EncodeToString(verRefDigest[:])

	requestID, err := uuid.NewV7()
	if err != nil {
		return AdminFulfillBannedUserDsrOutput{}, fmt.Errorf("generate gdpr_requests UUIDv7: %w", err)
	}

	var (
		persistedReq      repository.StoredGdprRequest
		persistedArtifact *repository.StoredGdprExportArtifact
		resultingStatus   domain.AccountStatus
	)
	err = runTx(ctx, s.tx, func(txCtx context.Context, tx repository.DBTX) error {
		lockedTarget, lockErr := s.users.GetUserByIDForUpdate(txCtx, tx, in.TargetUserID)
		if lockErr != nil {
			return lockErr
		}
		if lockedTarget.Status != domain.AccountStatusBanned {
			return fmt.Errorf("%w: target user is no longer BANNED (got %s)", domain.ErrFailedPrecondition, lockedTarget.Status)
		}
		resultingStatus = lockedTarget.Status

		dueAt := now.Add(gdprRequestDueDuration)
		adminID := actorUser.ID
		actorRole := actorUser.Role

		switch in.RequestType {
		case domain.GdprRequestTypeErasure:
			if s.tokens == nil || s.groups == nil || s.governance == nil {
				return fmt.Errorf("%w: erasure dependencies are not initialized", domain.ErrFailedPrecondition)
			}
			holdBasis := domain.LegalHoldBasisArt173EAbusePrevention
			if in.LegalHoldBasis != nil {
				holdBasis = *in.LegalHoldBasis
			}
			createdReq, createErr := s.gdpr.CreateGdprRequest(txCtx, tx, repository.StoredGdprRequest{
				ID:                 requestID,
				UserID:             lockedTarget.ID,
				Type:               domain.GdprRequestTypeErasure,
				Status:             domain.GdprRequestStatusInProgress,
				GroundsCode:        "OFFLINE_BANNED_USER_VERIFIED",
				LegalHoldBasis:     &holdBasis,
				RequestedByActorID: adminID,
				ResolvedByAdminID:  &adminID,
				RequestedAt:        now,
				DueAt:              dueAt,
				UpdatedAt:          now,
			})
			if createErr != nil {
				return createErr
			}

			doneReq, _, execErr := s.executeErasureTx(
				txCtx,
				tx,
				createdReq,
				lockedTarget,
				&adminID,
				&holdBasis,
				in.RetentionExpiresAt,
				cleanRationale,
				corrID,
				now,
			)
			if execErr != nil {
				return execErr
			}
			persistedReq = doneReq
			resultingStatus = domain.AccountStatusDeleted

		case domain.GdprRequestTypeAccessExport:
			openExp, openErr := s.gdpr.HasOpenGdprRequest(txCtx, tx, lockedTarget.ID, domain.GdprRequestTypeAccessExport)
			if openErr != nil {
				return openErr
			}
			if openExp {
				return fmt.Errorf("%w: an open ACCESS_EXPORT request already exists for user", domain.ErrConflict)
			}

			keyRec, keyErr := s.erasureKeys.Get(txCtx, tx, lockedTarget.ID)
			if keyErr != nil {
				return fmt.Errorf("load erasure key for banned user export: %w", keyErr)
			}
			if keyRec.Status == domain.ErasureKeyStatusShredded {
				return fmt.Errorf("%w: account PII key has already been shredded", domain.ErrFailedPrecondition)
			}

			profile, decErr := decryptStoredUser(txCtx, tx, s.erasureKeys, s.erasureKeyMgr, lockedTarget)
			if decErr != nil {
				return decErr
			}
			consentHistory, consErr := s.consents.ListConsentsNewestFirst(txCtx, tx, lockedTarget.ID)
			if consErr != nil {
				return consErr
			}
			snapshot, snapErr := s.gdpr.CollectUserAdminExportSnapshot(txCtx, tx, lockedTarget.ID)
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

			artifactID, idErr := uuid.NewV7()
			if idErr != nil {
				return fmt.Errorf("generate gdpr_export_artifacts UUIDv7: %w", idErr)
			}
			payloadEnc, sealErr := s.erasureKeyMgr.SealUserPIIWithRecord(
				txCtx,
				keyRec,
				uacrypto.PIIColumnGdprExportPayload,
				artifactID,
				payloadJSON,
			)
			if sealErr != nil {
				return fmt.Errorf("seal banned user GDPR export artifact: %w", sealErr)
			}
			sum := sha512.Sum384(payloadJSON)
			payloadSHA384 := hex.EncodeToString(sum[:])
			expiresAt := now.Add(s.exportTTL())
			completedAt := now

			reqRow, artRow, persistErr := s.gdpr.CreateAccessExportRequestAndArtifact(
				txCtx,
				tx,
				repository.StoredGdprRequest{
					ID:                 requestID,
					UserID:             lockedTarget.ID,
					Type:               domain.GdprRequestTypeAccessExport,
					Status:             domain.GdprRequestStatusCompleted,
					GroundsCode:        "OFFLINE_BANNED_USER_VERIFIED",
					ResolutionReason:   cleanRationale,
					RequestedByActorID: adminID,
					ResolvedByAdminID:  &adminID,
					RequestedAt:        now,
					DueAt:              dueAt,
					CompletedAt:        &completedAt,
					UpdatedAt:          now,
				},
				repository.StoredGdprExportArtifact{
					ID:                  artifactID,
					RequestID:           requestID,
					UserID:              lockedTarget.ID,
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
			persistedReq = reqRow
			persistedArtifact = &artRow

		default:
			completedAt := now
			createdReq, createErr := s.gdpr.CreateGdprRequest(txCtx, tx, repository.StoredGdprRequest{
				ID:                 requestID,
				UserID:             lockedTarget.ID,
				Type:               in.RequestType,
				Status:             domain.GdprRequestStatusCompleted,
				GroundsCode:        "OFFLINE_BANNED_USER_VERIFIED",
				ResolutionReason:   cleanRationale,
				LegalHoldBasis:     in.LegalHoldBasis,
				RequestedByActorID: adminID,
				ResolvedByAdminID:  &adminID,
				RequestedAt:        now,
				DueAt:              dueAt,
				CompletedAt:        &completedAt,
				UpdatedAt:          now,
			})
			if createErr != nil {
				return createErr
			}
			persistedReq = createdReq
		}

		reqID := persistedReq.ID
		if auditErr := recordAudit(txCtx, s.audit, tx, domain.AuditEntry{
			ActorUserID:    &adminID,
			ActorRole:      &actorRole,
			Action:         "USER_GDPR_BANNED_DSR_FULFILLED",
			TargetType:     "gdpr_request",
			TargetID:       &reqID,
			CorrelationID:  corrID,
			ServiceVersion: s.version,
			NewState: map[string]any{
				"request_type": persistedReq.Type.String(),
				"status":       persistedReq.Status.String(),
			},
			Metadata: map[string]any{
				"request_id":              persistedReq.ID.String(),
				"user_id":                 persistedReq.UserID.String(),
				"verification_ref_sha384": verRefSHA384,
				"reason_code":             "OFFLINE_BANNED_DSR_FULFILLED",
			},
		}); auditErr != nil {
			return auditErr
		}

		return enqueueResolvedEventTx(txCtx, s.outbox, tx, s.version, corrID, persistedReq, adminID, now)
	})
	if err != nil {
		return AdminFulfillBannedUserDsrOutput{}, err
	}

	s.recordSLAMetric(ctx, persistedReq.Type, persistedReq.Status)

	domReq, err := s.toDomainGdprRequest(ctx, s.readDB, persistedReq)
	if err != nil {
		return AdminFulfillBannedUserDsrOutput{}, err
	}

	var domArtifact *domain.GdprExportArtifact
	if persistedArtifact != nil {
		a := persistedArtifact.ToDomain()
		domArtifact = &a
	}

	return AdminFulfillBannedUserDsrOutput{
		Request:        domReq,
		AccountStatus:  resultingStatus,
		ExportArtifact: domArtifact,
		EvaluatedAt:    now,
		ServiceVersion: s.version,
	}, nil
}

func (s *GdprService) applyInterimRestrictionTx(
	txCtx context.Context,
	tx repository.DBTX,
	lockedUser repository.StoredUser,
	requestID uuid.UUID,
	ground domain.ProcessingRestrictionGround,
	corrID uuid.CorrelationID,
	now time.Time,
) ([]uuid.GroupID, int32, bool, bool, error) {
	if lockedUser.Status == domain.AccountStatusRestricted {
		return nil, 0, false, true, nil
	}
	if lockedUser.Status == domain.AccountStatusErasurePending {
		return nil, 0, false, false, fmt.Errorf("%w: cannot apply interim restriction while account is ERASURE_PENDING", domain.ErrFailedPrecondition)
	}
	userTr, stErr := s.users.SetAccountGDPRStatus(
		txCtx,
		tx,
		lockedUser.ID,
		[]domain.AccountStatus{domain.AccountStatusActive, domain.AccountStatusLocked},
		domain.AccountStatusRestricted,
		now,
	)
	if stErr != nil {
		return nil, 0, false, false, stErr
	}
	pausedIDs, revCount, revFull, revErr := s.revokeFullSessionsAndPauseGroupsTx(
		txCtx,
		tx,
		lockedUser,
		lockedUser.ID,
		lockedUser.Role,
		"GDPR_INTERIM_RESTRICTION",
		useradminv1.SessionRevocationReason_SESSION_REVOCATION_REASON_GDPR_RESTRICTED,
		useradminv1.SessionEndReason_SESSION_END_REASON_GDPR_RESTRICTED,
		corrID,
		now,
	)
	if revErr != nil {
		return nil, 0, false, false, revErr
	}

	actorRole := lockedUser.Role
	userUUID := lockedUser.ID.UUID()
	if auditErr := recordAudit(txCtx, s.audit, tx, domain.AuditEntry{
		ActorUserID:    &lockedUser.ID,
		ActorRole:      &actorRole,
		Action:         "USER_GDPR_PROCESSING_RESTRICTED",
		TargetType:     "user",
		TargetID:       &userUUID,
		CorrelationID:  corrID,
		ServiceVersion: s.version,
		OldState:       userTr.Old.ToAuditMap(),
		NewState:       userTr.New.ToAuditMap(),
		Metadata: map[string]any{
			"request_id":         requestID.String(),
			"restriction_ground": ground.String(),
			"paused_group_count": len(pausedIDs),
		},
	}); auditErr != nil {
		return nil, 0, false, false, auditErr
	}

	pausedProto := make([]*commonv1.Uuid, 0, len(pausedIDs))
	for _, gid := range pausedIDs {
		pausedProto = append(pausedProto, &commonv1.Uuid{Value: gid.String()})
	}
	if enqErr := enqueueDomainEvent(txCtx, s.outbox, tx, SubjectUserGdprProcessingRestricted, s.version, corrID, now, &useradminv1.UserGdprProcessingRestrictedEvent{
		RequestId:      &commonv1.Uuid{Value: requestID.String()},
		UserId:         &commonv1.Uuid{Value: lockedUser.ID.String()},
		Ground:         domainProcessingRestrictionGroundToProto(ground),
		PausedGroupIds: pausedProto,
		RestrictedAt:   timestamppb.New(now),
	}); enqErr != nil {
		return nil, 0, false, false, enqErr
	}

	return pausedIDs, revCount, revFull, true, nil
}

func (s *GdprService) sealUserGdprStatement(
	ctx context.Context,
	db repository.DBTX,
	userID uuid.UserID,
	requestID uuid.UUID,
	plaintext string,
) ([]byte, error) {
	if strings.TrimSpace(plaintext) == "" {
		return nil, nil
	}
	keyRec, err := s.erasureKeys.Get(ctx, db, userID)
	if err != nil {
		return nil, fmt.Errorf("load erasure key for statement encryption: %w", err)
	}
	if keyRec.Status == domain.ErasureKeyStatusShredded {
		return nil, fmt.Errorf("%w: account PII key has been shredded", domain.ErrFailedPrecondition)
	}
	sealed, err := s.erasureKeyMgr.SealUserPIIWithRecord(ctx, keyRec, uacrypto.PIIColumnGdprRequestUserStatement, requestID, []byte(plaintext))
	if err != nil {
		return nil, fmt.Errorf("encrypt user statement: %w", err)
	}
	return sealed, nil
}

func (s *GdprService) listGdprRequestsInternal(ctx context.Context, filter repository.GdprRequestFilter) (GdprRequestListOutput, error) {
	page, err := s.gdpr.ListGdprRequests(ctx, s.readDB, filter)
	if err != nil {
		return GdprRequestListOutput{}, err
	}
	reqs := make([]domain.GdprRequest, 0, len(page.Requests))
	for _, stored := range page.Requests {
		dom, convErr := s.toDomainGdprRequest(ctx, s.readDB, stored)
		if convErr != nil {
			return GdprRequestListOutput{}, convErr
		}
		reqs = append(reqs, dom)
	}
	return GdprRequestListOutput{
		Requests:       reqs,
		NextCursor:     page.NextCursor,
		HasMore:        page.HasMore,
		ServiceVersion: s.version,
	}, nil
}

func (s *GdprService) loadAdminWithFreshStepUpAndRationale(
	ctx context.Context,
	actor Actor,
	rawRationale string,
	now time.Time,
) (repository.StoredUser, string, error) {
	cleanRationale, err := domain.ValidateRequiredSafeText("rationale", rawRationale, 1, domain.MaxGdprRationaleLength)
	if err != nil {
		return repository.StoredUser{}, "", err
	}
	actorUser, actorSess, err := s.loadGdprActor(ctx, s.readDB, actor, now)
	if err != nil {
		return repository.StoredUser{}, "", err
	}
	if adminErr := s.requireAdminFreshStepUp(actorUser, actorSess, actor, now); adminErr != nil {
		return repository.StoredUser{}, "", adminErr
	}
	return actorUser, cleanRationale, nil
}

func (s *GdprService) requireAdminFreshStepUp(
	actorUser repository.StoredUser,
	actorSess *repository.StoredSession,
	actor Actor,
	now time.Time,
) error {
	if actorUser.Role != domain.RoleSystemAdmin || actorUser.Status != domain.AccountStatusActive {
		return fmt.Errorf("%w: active SYSTEM_ADMIN role is required", domain.ErrPermissionDenied)
	}
	if actorUser.MustChangePassword {
		return fmt.Errorf("%w: SYSTEM_ADMIN onboarding password rotation must be completed first", domain.ErrPermissionDenied)
	}
	if actorSess != nil && actorSess.Scope != domain.SessionScopeFull {
		return fmt.Errorf("%w: FULL session scope is required for administrative GDPR operations", domain.ErrPermissionDenied)
	}
	if !isFreshMFAStepUp(actorUser, actorSess, actor, s.cfg.AuthPolicy.MFAStepUpMaxAge, now) {
		return fmt.Errorf("%w: fresh <= 5 min MFA step-up is required for administrative GDPR operations", domain.ErrUnauthenticated)
	}
	return nil
}

func enqueueResolvedEventTx(
	txCtx context.Context,
	outbox OutboxEnqueuer,
	tx repository.DBTX,
	version string,
	corrID uuid.CorrelationID,
	req repository.StoredGdprRequest,
	adminID uuid.UserID,
	now time.Time,
) error {
	protoHold := useradminv1.LegalHoldBasis_LEGAL_HOLD_BASIS_UNSPECIFIED
	if req.LegalHoldBasis != nil {
		protoHold = domainLegalHoldBasisToProto(*req.LegalHoldBasis)
	}
	return enqueueDomainEvent(txCtx, outbox, tx, SubjectUserGdprRequestResolved, version, corrID, now, &useradminv1.UserGdprRequestResolvedEvent{
		RequestId:         &commonv1.Uuid{Value: req.ID.String()},
		UserId:            &commonv1.Uuid{Value: req.UserID.String()},
		RequestType:       domainGdprRequestTypeToProto(req.Type),
		Status:            domainGdprRequestStatusToProto(req.Status),
		LegalHoldBasis:    protoHold,
		ResolvedByAdminId: &commonv1.Uuid{Value: adminID.String()},
		ResolvedAt:        timestamppb.New(now),
	})
}

func domainProcessingRestrictionGroundToProto(g domain.ProcessingRestrictionGround) useradminv1.ProcessingRestrictionGround {
	switch g {
	case domain.ProcessingRestrictionGroundAccuracyContested:
		return useradminv1.ProcessingRestrictionGround_PROCESSING_RESTRICTION_GROUND_ACCURACY_CONTESTED
	case domain.ProcessingRestrictionGroundUnlawfulProcessingOpposedErasure:
		return useradminv1.ProcessingRestrictionGround_PROCESSING_RESTRICTION_GROUND_UNLAWFUL_PROCESSING_OPPOSED_ERASURE
	case domain.ProcessingRestrictionGroundLegalClaimsRetention:
		return useradminv1.ProcessingRestrictionGround_PROCESSING_RESTRICTION_GROUND_LEGAL_CLAIMS_RETENTION
	case domain.ProcessingRestrictionGroundPendingObjectionVerification:
		return useradminv1.ProcessingRestrictionGround_PROCESSING_RESTRICTION_GROUND_PENDING_OBJECTION_VERIFICATION
	default:
		return useradminv1.ProcessingRestrictionGround_PROCESSING_RESTRICTION_GROUND_UNSPECIFIED
	}
}

func domainObjectionScopeToProto(o domain.ObjectionScope) useradminv1.ObjectionScope {
	switch o {
	case domain.ObjectionScopeSessionSecurityMetadata:
		return useradminv1.ObjectionScope_OBJECTION_SCOPE_SESSION_SECURITY_METADATA
	case domain.ObjectionScopeCommunityAlmanacAttribution:
		return useradminv1.ObjectionScope_OBJECTION_SCOPE_COMMUNITY_ALMANAC_ATTRIBUTION
	case domain.ObjectionScopeGovernanceAuditInterest:
		return useradminv1.ObjectionScope_OBJECTION_SCOPE_GOVERNANCE_AUDIT_INTEREST
	default:
		return useradminv1.ObjectionScope_OBJECTION_SCOPE_UNSPECIFIED
	}
}

func domainLegalHoldBasisToProto(b domain.LegalHoldBasis) useradminv1.LegalHoldBasis {
	switch b {
	case domain.LegalHoldBasisArt173BLegalObligation:
		return useradminv1.LegalHoldBasis_LEGAL_HOLD_BASIS_ART_17_3_B_LEGAL_OBLIGATION
	case domain.LegalHoldBasisArt173EAbusePrevention:
		return useradminv1.LegalHoldBasis_LEGAL_HOLD_BASIS_ART_17_3_E_ABUSE_PREVENTION
	case domain.LegalHoldBasisArt173ELegalClaims:
		return useradminv1.LegalHoldBasis_LEGAL_HOLD_BASIS_ART_17_3_E_LEGAL_CLAIMS
	default:
		return useradminv1.LegalHoldBasis_LEGAL_HOLD_BASIS_UNSPECIFIED
	}
}

func domainGdprRequestTypeToProto(t domain.GdprRequestType) useradminv1.GdprRequestType {
	switch t {
	case domain.GdprRequestTypeAccessExport:
		return useradminv1.GdprRequestType_GDPR_REQUEST_TYPE_ACCESS_EXPORT
	case domain.GdprRequestTypeRectification:
		return useradminv1.GdprRequestType_GDPR_REQUEST_TYPE_RECTIFICATION
	case domain.GdprRequestTypeErasure:
		return useradminv1.GdprRequestType_GDPR_REQUEST_TYPE_ERASURE
	case domain.GdprRequestTypeRestriction:
		return useradminv1.GdprRequestType_GDPR_REQUEST_TYPE_RESTRICTION
	case domain.GdprRequestTypeObjection:
		return useradminv1.GdprRequestType_GDPR_REQUEST_TYPE_OBJECTION
	default:
		return useradminv1.GdprRequestType_GDPR_REQUEST_TYPE_UNSPECIFIED
	}
}

func domainGdprRequestStatusToProto(st domain.GdprRequestStatus) useradminv1.GdprRequestStatus {
	switch st {
	case domain.GdprRequestStatusPending:
		return useradminv1.GdprRequestStatus_GDPR_REQUEST_STATUS_PENDING
	case domain.GdprRequestStatusInProgress:
		return useradminv1.GdprRequestStatus_GDPR_REQUEST_STATUS_IN_PROGRESS
	case domain.GdprRequestStatusGracePeriod:
		return useradminv1.GdprRequestStatus_GDPR_REQUEST_STATUS_GRACE_PERIOD
	case domain.GdprRequestStatusCompleted:
		return useradminv1.GdprRequestStatus_GDPR_REQUEST_STATUS_COMPLETED
	case domain.GdprRequestStatusRejected:
		return useradminv1.GdprRequestStatus_GDPR_REQUEST_STATUS_REJECTED
	case domain.GdprRequestStatusCancelled:
		return useradminv1.GdprRequestStatus_GDPR_REQUEST_STATUS_CANCELLED //nolint:misspell // Generated Protobuf enum identifier matches schema literal.
	case domain.GdprRequestStatusPartiallyRetainedLegalHold:
		return useradminv1.GdprRequestStatus_GDPR_REQUEST_STATUS_PARTIALLY_RETAINED_LEGAL_HOLD
	default:
		return useradminv1.GdprRequestStatus_GDPR_REQUEST_STATUS_UNSPECIFIED
	}
}
