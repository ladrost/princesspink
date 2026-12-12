// SPDX-License-Identifier: BSD-3-Clause

package service

import (
	"context"
	"crypto/rand"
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

// RequestAccountErasureInput carries parameters for [GdprService.RequestAccountErasure].
type RequestAccountErasureInput struct {
	// Actor identifies the authenticated data subject requesting Art. 17 erasure.
	Actor Actor

	// CurrentPassword verifies fresh caller password credentials.
	CurrentPassword string

	// TOTPCode carries an optional 6-digit RFC 6238 code when MFA is enabled.
	TOTPCode *string

	// ConfirmIrreversible must be true to acknowledge irreversible PII erasure.
	ConfirmIrreversible bool

	// ExecuteImmediatelyIfAllowed requests immediate Phase B erasure strictly
	// when GDPR_ERASURE_GRACE_PERIOD == 0 in local or dev environments.
	ExecuteImmediatelyIfAllowed bool
}

// RequestAccountErasureOutput returns the scheduled or immediately completed
// ERASURE DSR alongside account status, paused GM Groups, and revoked FULL sessions.
type RequestAccountErasureOutput struct {
	// Request is the persisted ERASURE GdprRequest record.
	Request domain.GdprRequest

	// AccountStatus is ERASURE_PENDING or DELETED when executed immediately.
	AccountStatus domain.AccountStatus

	// PausedGroupIDs lists managed Groups transitioned to PAUSED_NO_GM.
	PausedGroupIDs []uuid.GroupID

	// RevokedSessionCount is the number of FULL sessions revoked immediately.
	RevokedSessionCount int32

	// ServiceVersion is the embedded user-admin SemVer string.
	ServiceVersion string
}

// CancelAccountErasureInput carries parameters for [GdprService.CancelAccountErasure].
type CancelAccountErasureInput struct {
	// Actor identifies the authenticated caller in PRIVACY_ONLY scope.
	Actor Actor

	// RequestID optionally targets a specific GRACE_PERIOD ERASURE DSR.
	RequestID *uuid.UUID
}

// CancelAccountErasureOutput confirms withdrawal of a scheduled erasure prior
// to execute_after and restoration of ACTIVE account status.
type CancelAccountErasureOutput struct {
	// Request is the updated canceled ERASURE GdprRequest.
	Request domain.GdprRequest

	// AccountStatus is the restored ACTIVE account status.
	AccountStatus domain.AccountStatus

	// ServiceVersion is the embedded user-admin SemVer string.
	ServiceVersion string
}

// ExecuteScheduledErasureInput carries parameters for [GdprService.ExecuteScheduledErasure].
type ExecuteScheduledErasureInput struct {
	// Actor optionally identifies an MFA-verified SYSTEM_ADMIN; nil indicates
	// trusted internal execution from user-admin gdpr-sweep.
	Actor *Actor

	// RequestID identifies the due GRACE_PERIOD ERASURE DSR.
	RequestID uuid.UUID

	// CorrelationID propagates end-to-end audit and outbox traceability.
	CorrelationID uuid.CorrelationID
}

// ExecuteScheduledErasureOutput confirms irreversible Phase B crypto-shredding.
type ExecuteScheduledErasureOutput struct {
	// Request is the terminal COMPLETED or PARTIALLY_RETAINED_LEGAL_HOLD ERASURE DSR.
	Request domain.GdprRequest

	// AccountStatus is the sealed DELETED account status.
	AccountStatus domain.AccountStatus

	// ErasedAt is the UTC timestamp when user_erasure_keys was shredded and sealed.
	ErasedAt time.Time

	// ServiceVersion is the embedded user-admin SemVer string.
	ServiceVersion string
}

// RecordRecipientErasureAckInput carries parameters for
// [GdprService.RecordRecipientErasureAck].
type RecordRecipientErasureAckInput struct {
	// RequestID identifies the ERASURE or RESTRICTION DSR being acknowledged.
	RequestID uuid.UUID

	// UserID identifies the affected non-PII data subject UUIDv7.
	UserID uuid.UserID

	// RecipientService is the canonical internal microservice identifier.
	RecipientService string

	// Status reports ACKNOWLEDGED or FAILED.
	Status domain.GdprRecipientAckStatus

	// RecipientServiceVersion records the SemVer build of the downstream service.
	RecipientServiceVersion string

	// CorrelationID propagates audit traceability.
	CorrelationID uuid.CorrelationID
}

// RecordRecipientErasureAckOutput returns the persisted Art. 19 acknowledgment.
type RecordRecipientErasureAckOutput struct {
	// Acknowledgment is the persisted Art. 19 recipient fulfillment record.
	Acknowledgment domain.GdprRecipientAcknowledgment

	// ServiceVersion is the embedded user-admin SemVer string.
	ServiceVersion string
}

// RequestAccountErasure authenticates the caller via current password and MFA,
// rejects self-erasure by the sole remaining active SYSTEM_ADMIN (Art. 17(3)(b)),
// transitions the account to ERASURE_PENDING (or executes Phase B immediately when
// GDPR_ERASURE_GRACE_PERIOD == 0 in local/dev), revokes FULL sessions, pauses
// GM-managed Groups to PAUSED_NO_GM, cancels open promotion requests and Group
// invitations, and emits user.gdpr.erasure.requested (ADR-0025).
func (s *GdprService) RequestAccountErasure(ctx context.Context, in RequestAccountErasureInput) (RequestAccountErasureOutput, error) {
	ctx, corrID := resolveCorrelationID(ctx, in.Actor.CorrelationID)
	now := s.now()

	if !in.ConfirmIrreversible {
		return RequestAccountErasureOutput{}, fmt.Errorf("%w: confirm_irreversible must be true", domain.ErrInvalidArgument)
	}
	if strings.TrimSpace(in.CurrentPassword) == "" {
		return RequestAccountErasureOutput{}, fmt.Errorf("%w: current_password is required", domain.ErrInvalidArgument)
	}
	if s.tokens == nil || s.groups == nil || s.governance == nil {
		return RequestAccountErasureOutput{}, fmt.Errorf("%w: erasure dependencies are not initialized", domain.ErrFailedPrecondition)
	}

	actorUser, actorSess, err := s.loadGdprActor(ctx, s.readDB, in.Actor, now)
	if err != nil {
		return RequestAccountErasureOutput{}, err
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
		in.CurrentPassword,
		in.TOTPCode,
		false,
		now,
	)
	if err != nil {
		return RequestAccountErasureOutput{}, err
	}

	requestID, err := uuid.NewV7()
	if err != nil {
		return RequestAccountErasureOutput{}, fmt.Errorf("generate gdpr_requests UUIDv7: %w", err)
	}

	executeImmediate := in.ExecuteImmediatelyIfAllowed && s.allowImmediateLocalDevErasure()
	executeAfter := now.Add(s.cfg.GDPR.ErasureGracePeriod)
	dueAt := now.Add(gdprRequestDueDuration)

	var (
		persistedReq        repository.StoredGdprRequest
		resultingStatus     domain.AccountStatus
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
			return fmt.Errorf("%w: account has already been erased", domain.ErrUserDeletedImmutable)
		}
		if lockedUser.Status == domain.AccountStatusErasurePending {
			return fmt.Errorf("%w: account erasure is already scheduled", domain.ErrConflict)
		}
		if lockedUser.Status == domain.AccountStatusBanned ||
			lockedUser.Status == domain.AccountStatusSuspended ||
			lockedUser.Status == domain.AccountStatusPendingVerification {
			return fmt.Errorf("%w: account in %s status cannot initiate self-service erasure", domain.ErrFailedPrecondition, lockedUser.Status)
		}

		// Art. 17(3)(b): never allow the sole active SYSTEM_ADMIN to lock out controller oversight.
		if adminErr := s.ensureNotSoleActiveSystemAdminTx(txCtx, tx, lockedUser); adminErr != nil {
			return adminErr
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

		openErasure, openErr := s.gdpr.HasOpenGdprRequest(txCtx, tx, lockedUser.ID, domain.GdprRequestTypeErasure)
		if openErr != nil {
			return openErr
		}
		if openErasure {
			return fmt.Errorf("%w: an open ERASURE request already exists for user", domain.ErrConflict)
		}

		userTr, stErr := s.users.SetAccountGDPRStatus(
			txCtx,
			tx,
			lockedUser.ID,
			[]domain.AccountStatus{domain.AccountStatusActive, domain.AccountStatusLocked, domain.AccountStatusRestricted},
			domain.AccountStatusErasurePending,
			now,
		)
		if stErr != nil {
			return stErr
		}
		lockedUser.Status = domain.AccountStatusErasurePending
		resultingStatus = domain.AccountStatusErasurePending

		var revErr error
		pausedGroupIDs, revokedSessionCount, revokedFull, revErr = s.revokeFullSessionsAndPauseGroupsTx(
			txCtx,
			tx,
			lockedUser,
			lockedUser.ID,
			lockedUser.Role,
			"GDPR_ERASURE",
			useradminv1.SessionRevocationReason_SESSION_REVOCATION_REASON_GDPR_ERASURE,
			useradminv1.SessionEndReason_SESSION_END_REASON_GDPR_ERASURE,
			corrID,
			now,
		)
		if revErr != nil {
			return revErr
		}

		if _, promoErr := s.cancelOpenPromotionsAndInvitationsTx(txCtx, tx, lockedUser, corrID, now); promoErr != nil {
			return promoErr
		}

		createdReq, createErr := s.gdpr.CreateGdprRequest(txCtx, tx, repository.StoredGdprRequest{
			ID:                 requestID,
			UserID:             lockedUser.ID,
			Type:               domain.GdprRequestTypeErasure,
			Status:             domain.GdprRequestStatusGracePeriod,
			GroundsCode:        "ART_17_SELF_SERVICE",
			RequestedByActorID: lockedUser.ID,
			RequestedAt:        now,
			DueAt:              dueAt,
			ExecuteAfter:       &executeAfter,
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
			Action:         "USER_GDPR_ERASURE_REQUESTED",
			TargetType:     "user",
			TargetID:       &userUUID,
			CorrelationID:  corrID,
			ServiceVersion: s.version,
			OldState:       userTr.Old.ToAuditMap(),
			NewState:       userTr.New.ToAuditMap(),
			Metadata: map[string]any{
				"request_id":          requestID.String(),
				"request_type":        domain.GdprRequestTypeErasure.String(),
				"status":              domain.GdprRequestStatusGracePeriod.String(),
				"immediate_execution": executeImmediate,
				"paused_group_count":  len(pausedGroupIDs),
			},
		}); auditErr != nil {
			return auditErr
		}

		pausedProto := make([]*commonv1.Uuid, 0, len(pausedGroupIDs))
		for _, gid := range pausedGroupIDs {
			pausedProto = append(pausedProto, &commonv1.Uuid{Value: gid.String()})
		}
		if enqErr := enqueueDomainEvent(txCtx, s.outbox, tx, SubjectUserGdprErasureRequested, s.version, corrID, now, &useradminv1.UserGdprErasureRequestedEvent{
			RequestId:      &commonv1.Uuid{Value: requestID.String()},
			UserId:         &commonv1.Uuid{Value: lockedUser.ID.String()},
			ExecuteAfter:   timestamppb.New(executeAfter.UTC()),
			PausedGroupIds: pausedProto,
			RequestedAt:    timestamppb.New(now),
		}); enqErr != nil {
			return enqErr
		}

		if executeImmediate {
			doneReq, _, execErr := s.executeErasureTx(
				txCtx,
				tx,
				persistedReq,
				lockedUser,
				nil,
				nil,
				nil,
				"IMMEDIATE_EXECUTION_LOCAL_DEV",
				corrID,
				now,
			)
			if execErr != nil {
				return execErr
			}
			persistedReq = doneReq
			resultingStatus = domain.AccountStatusDeleted
		}
		return nil
	})
	if err != nil {
		return RequestAccountErasureOutput{}, err
	}

	if revokedFull {
		s.refreshPresenceBestEffort(ctx, now, actorUser.Role)
	}
	if persistedReq.Status == domain.GdprRequestStatusGracePeriod {
		s.recordSLAMetric(ctx, domain.GdprRequestTypeErasure, domain.GdprRequestStatusGracePeriod)
	} else {
		s.recordSLAMetric(ctx, domain.GdprRequestTypeErasure, persistedReq.Status)
	}

	domReq, err := s.toDomainGdprRequest(ctx, s.readDB, persistedReq)
	if err != nil {
		return RequestAccountErasureOutput{}, err
	}

	return RequestAccountErasureOutput{
		Request:             domReq,
		AccountStatus:       resultingStatus,
		PausedGroupIDs:      pausedGroupIDs,
		RevokedSessionCount: revokedSessionCount,
		ServiceVersion:      s.version,
	}, nil
}

// CancelAccountErasure withdraws a scheduled GRACE_PERIOD erasure strictly
// before execute_after, restores ACTIVE account status, and emits
// user.gdpr.erasure.cancelled (ADR-0025).
func (s *GdprService) CancelAccountErasure(ctx context.Context, in CancelAccountErasureInput) (CancelAccountErasureOutput, error) {
	ctx, corrID := resolveCorrelationID(ctx, in.Actor.CorrelationID)
	now := s.now()

	if in.RequestID != nil && in.RequestID.IsNil() {
		return CancelAccountErasureOutput{}, fmt.Errorf("%w: request_id must not be nil", domain.ErrInvalidArgument)
	}

	actorUser, _, err := s.loadGdprActor(ctx, s.readDB, in.Actor, now)
	if err != nil {
		return CancelAccountErasureOutput{}, err
	}

	var persistedReq repository.StoredGdprRequest
	err = runTx(ctx, s.tx, func(txCtx context.Context, tx repository.DBTX) error {
		lockedUser, lockErr := s.users.GetUserByIDForUpdate(txCtx, tx, actorUser.ID)
		if lockErr != nil {
			return lockErr
		}
		if lockedUser.Status != domain.AccountStatusErasurePending {
			return fmt.Errorf("%w: account is not in ERASURE_PENDING grace period", domain.ErrFailedPrecondition)
		}

		var (
			req    repository.StoredGdprRequest
			reqErr error
		)
		if in.RequestID != nil {
			req, reqErr = s.gdpr.GetGdprRequestByIDForUpdate(txCtx, tx, *in.RequestID)
		} else {
			req, reqErr = s.gdpr.GetOpenGdprRequestByUserAndTypeForUpdate(txCtx, tx, lockedUser.ID, domain.GdprRequestTypeErasure)
		}
		if reqErr != nil {
			return reqErr
		}
		if req.UserID != lockedUser.ID || req.Type != domain.GdprRequestTypeErasure {
			return fmt.Errorf("%w: erasure request does not belong to caller", domain.ErrPermissionDenied)
		}
		if req.Status != domain.GdprRequestStatusGracePeriod {
			return fmt.Errorf("%w: erasure request status %s cannot be withdrawn", domain.ErrFailedPrecondition, req.Status)
		}
		if req.ExecuteAfter == nil || !req.ExecuteAfter.After(now) {
			return fmt.Errorf("%w: erasure grace period has already elapsed", domain.ErrFailedPrecondition)
		}

		userTr, stErr := s.users.SetAccountGDPRStatus(
			txCtx,
			tx,
			lockedUser.ID,
			[]domain.AccountStatus{domain.AccountStatusErasurePending},
			domain.AccountStatusActive,
			now,
		)
		if stErr != nil {
			return stErr
		}

		req.Status = domain.GdprRequestStatusCancelled
		req.ResolutionReason = "DATA_SUBJECT_WITHDREW_IN_GRACE_PERIOD"
		req.CompletedAt = &now
		req.UpdatedAt = now
		updatedReq, updErr := s.gdpr.UpdateGdprRequest(txCtx, tx, req)
		if updErr != nil {
			return updErr
		}
		persistedReq = updatedReq

		actorRole := lockedUser.Role
		userUUID := lockedUser.ID.UUID()
		if auditErr := recordAudit(txCtx, s.audit, tx, domain.AuditEntry{
			ActorUserID:    &lockedUser.ID,
			ActorRole:      &actorRole,
			Action:         "USER_GDPR_ERASURE_CANCELLED", //nolint:misspell // Matches canonical audit/DSR CANCELLED naming across user-admin (ADR-0025).
			TargetType:     "user",
			TargetID:       &userUUID,
			CorrelationID:  corrID,
			ServiceVersion: s.version,
			OldState:       userTr.Old.ToAuditMap(),
			NewState:       userTr.New.ToAuditMap(),
			Metadata: map[string]any{
				"request_id":   persistedReq.ID.String(),
				"request_type": domain.GdprRequestTypeErasure.String(),
				"status":       domain.GdprRequestStatusCancelled.String(),
			},
		}); auditErr != nil {
			return auditErr
		}

		return enqueueDomainEvent(txCtx, s.outbox, tx, SubjectUserGdprErasureCancelled, s.version, corrID, now, &useradminv1.UserGdprErasureCancelledEvent{
			RequestId:   &commonv1.Uuid{Value: persistedReq.ID.String()},
			UserId:      &commonv1.Uuid{Value: lockedUser.ID.String()},
			CancelledAt: timestamppb.New(now),
		})
	})
	if err != nil {
		return CancelAccountErasureOutput{}, err
	}

	s.recordSLAMetric(ctx, domain.GdprRequestTypeErasure, domain.GdprRequestStatusCancelled)

	domReq, err := s.toDomainGdprRequest(ctx, s.readDB, persistedReq)
	if err != nil {
		return CancelAccountErasureOutput{}, err
	}

	return CancelAccountErasureOutput{
		Request:        domReq,
		AccountStatus:  domain.AccountStatusActive,
		ServiceVersion: s.version,
	}, nil
}

// ExecuteScheduledErasure performs irreversible Art. 17 Phase B cryptographic
// erasure on a due GRACE_PERIOD ERASURE DSR (invoked by an MFA-verified
// SYSTEM_ADMIN or internal gdpr-sweep worker) (ADR-0024, ADR-0025).
func (s *GdprService) ExecuteScheduledErasure(ctx context.Context, in ExecuteScheduledErasureInput) (ExecuteScheduledErasureOutput, error) {
	ctx, corrID := resolveCorrelationID(ctx, in.CorrelationID)
	now := s.now()

	if in.RequestID.IsNil() {
		return ExecuteScheduledErasureOutput{}, fmt.Errorf("%w: request_id must not be nil", domain.ErrInvalidArgument)
	}
	if s.tokens == nil || s.groups == nil || s.governance == nil {
		return ExecuteScheduledErasureOutput{}, fmt.Errorf("%w: erasure dependencies are not initialized", domain.ErrFailedPrecondition)
	}

	var adminIDPtr *uuid.UserID
	if in.Actor != nil {
		adminUser, adminSess, authErr := s.loadGdprActor(ctx, s.readDB, *in.Actor, now)
		if authErr != nil {
			return ExecuteScheduledErasureOutput{}, authErr
		}
		if adminErr := s.requireAdminFullRead(adminUser, adminSess); adminErr != nil {
			return ExecuteScheduledErasureOutput{}, adminErr
		}
		adminID := adminUser.ID
		adminIDPtr = &adminID
	}

	var (
		persistedReq repository.StoredGdprRequest
		priorRole    domain.Role
	)
	err := runTx(ctx, s.tx, func(txCtx context.Context, tx repository.DBTX) error {
		req, reqErr := s.gdpr.GetGdprRequestByIDForUpdate(txCtx, tx, in.RequestID)
		if reqErr != nil {
			return reqErr
		}
		if req.Type != domain.GdprRequestTypeErasure {
			return fmt.Errorf("%w: request %s is not an ERASURE DSR", domain.ErrFailedPrecondition, req.ID)
		}
		if req.Status != domain.GdprRequestStatusGracePeriod {
			return fmt.Errorf("%w: erasure request is in %s status, expected GRACE_PERIOD", domain.ErrFailedPrecondition, req.Status)
		}
		if req.ExecuteAfter != nil && req.ExecuteAfter.After(now) {
			return fmt.Errorf("%w: erasure grace period has not expired until %s", domain.ErrFailedPrecondition, req.ExecuteAfter.UTC().Format(time.RFC3339))
		}

		lockedUser, lockErr := s.users.GetUserByIDForUpdate(txCtx, tx, req.UserID)
		if lockErr != nil {
			return lockErr
		}
		if lockedUser.Status == domain.AccountStatusDeleted {
			return fmt.Errorf("%w: account has already been erased", domain.ErrUserDeletedImmutable)
		}
		priorRole = lockedUser.Role

		doneReq, _, execErr := s.executeErasureTx(
			txCtx,
			tx,
			req,
			lockedUser,
			adminIDPtr,
			nil,
			nil,
			"SCHEDULED_GRACE_PERIOD_EXECUTED",
			corrID,
			now,
		)
		if execErr != nil {
			return execErr
		}
		persistedReq = doneReq
		return nil
	})
	if err != nil {
		return ExecuteScheduledErasureOutput{}, err
	}

	s.refreshPresenceBestEffort(ctx, now, priorRole)
	s.recordSLAMetric(ctx, domain.GdprRequestTypeErasure, persistedReq.Status)

	domReq, err := s.toDomainGdprRequest(ctx, s.readDB, persistedReq)
	if err != nil {
		return ExecuteScheduledErasureOutput{}, err
	}

	return ExecuteScheduledErasureOutput{
		Request:        domReq,
		AccountStatus:  domain.AccountStatusDeleted,
		ErasedAt:       now,
		ServiceVersion: s.version,
	}, nil
}

// RecordRecipientErasureAck records Art. 19 downstream microservice fulfillment
// (ACKNOWLEDGED or FAILED) for an ERASURE or RESTRICTION DSR (ADR-0025).
func (s *GdprService) RecordRecipientErasureAck(ctx context.Context, in RecordRecipientErasureAckInput) (RecordRecipientErasureAckOutput, error) {
	ctx, corrID := resolveCorrelationID(ctx, in.CorrelationID)
	now := s.now()

	if in.RequestID.IsNil() || in.UserID.IsNil() {
		return RecordRecipientErasureAckOutput{}, fmt.Errorf("%w: request_id and user_id are required", domain.ErrInvalidArgument)
	}
	serviceName := strings.TrimSpace(in.RecipientService)
	if !isCanonicalGdprRecipientService(serviceName) {
		return RecordRecipientErasureAckOutput{}, fmt.Errorf("%w: unknown recipient_service %q", domain.ErrInvalidArgument, in.RecipientService)
	}
	if in.Status != domain.GdprRecipientAckStatusAcknowledged && in.Status != domain.GdprRecipientAckStatusFailed {
		return RecordRecipientErasureAckOutput{}, fmt.Errorf("%w: ack status must be ACKNOWLEDGED or FAILED", domain.ErrInvalidArgument)
	}
	svcVer := strings.TrimSpace(in.RecipientServiceVersion)
	if svcVer == "" || len(svcVer) > 64 {
		return RecordRecipientErasureAckOutput{}, fmt.Errorf("%w: recipient_service_version must be 1..64 characters", domain.ErrInvalidArgument)
	}

	var persisted domain.GdprRecipientAcknowledgment
	err := runTx(ctx, s.tx, func(txCtx context.Context, tx repository.DBTX) error {
		req, reqErr := s.gdpr.GetGdprRequestByIDForUpdate(txCtx, tx, in.RequestID)
		if reqErr != nil {
			return reqErr
		}
		if req.UserID != in.UserID {
			return fmt.Errorf("%w: user_id does not match request %s", domain.ErrFailedPrecondition, req.ID)
		}
		if req.Type != domain.GdprRequestTypeErasure && req.Type != domain.GdprRequestTypeRestriction {
			return fmt.Errorf("%w: Art. 19 acks apply only to ERASURE or RESTRICTION DSRs", domain.ErrFailedPrecondition)
		}

		var ackAt *time.Time
		if in.Status == domain.GdprRecipientAckStatusAcknowledged {
			ts := now
			ackAt = &ts
		}
		var upErr error
		persisted, upErr = s.gdpr.UpsertRecipientAcknowledgment(txCtx, tx, domain.GdprRecipientAcknowledgment{
			RequestID:        req.ID,
			RecipientService: serviceName,
			Status:           in.Status,
			ServiceVersion:   svcVer,
			AcknowledgedAt:   ackAt,
			UpdatedAt:        now,
		})
		if upErr != nil {
			return upErr
		}

		reqID := req.ID
		return recordAudit(txCtx, s.audit, tx, domain.AuditEntry{
			Action:         "USER_GDPR_RECIPIENT_ACK_RECORDED",
			TargetType:     "gdpr_request",
			TargetID:       &reqID,
			CorrelationID:  corrID,
			ServiceVersion: s.version,
			NewState: map[string]any{
				"recipient_service": serviceName,
				"status":            in.Status.String(),
			},
			Metadata: map[string]any{
				"request_id":        req.ID.String(),
				"user_id":           req.UserID.String(),
				"recipient_service": serviceName,
				"service_version":   svcVer,
			},
		})
	})
	if err != nil {
		return RecordRecipientErasureAckOutput{}, err
	}

	return RecordRecipientErasureAckOutput{
		Acknowledgment: persisted,
		ServiceVersion: s.version,
	}, nil
}

// executeErasureTx executes irreversible GDPR Art. 17 Phase B crypto-shredding
// inside tx: shredding user_erasure_keys, hard-deleting MFA/tokens, wiping
// export payloads, scrubbing sessions/promotion/DSR statements, pausing GM Groups,
// stamping bounded Art. 17(3)(e) user_bans holds when applicable, sealing users
// as DELETED with a random 48-byte email_bidx, seeding Art. 19 recipient rows,
// and enqueueing user.gdpr.erasure.completed.
func (s *GdprService) executeErasureTx(
	txCtx context.Context,
	tx repository.DBTX,
	req repository.StoredGdprRequest,
	lockedUser repository.StoredUser,
	resolvedByAdminID *uuid.UserID,
	explicitHoldBasis *domain.LegalHoldBasis,
	explicitRetentionUntil *time.Time,
	resolutionReason string,
	corrID uuid.CorrelationID,
	now time.Time,
) (repository.StoredGdprRequest, bool, error) {
	if s.tokens == nil || s.groups == nil || s.governance == nil {
		return repository.StoredGdprRequest{}, false, fmt.Errorf("%w: erasure dependencies are not initialized", domain.ErrFailedPrecondition)
	}
	if lockedUser.Status == domain.AccountStatusDeleted {
		return repository.StoredGdprRequest{}, false, fmt.Errorf("%w: account has already been erased", domain.ErrUserDeletedImmutable)
	}
	if err := s.ensureNotSoleActiveSystemAdminTx(txCtx, tx, lockedUser); err != nil {
		return repository.StoredGdprRequest{}, false, err
	}

	priorRole := lockedUser.Role

	// Pause any remaining active GM Groups and cancel pending invitations/promotions.
	if _, _, _, err := s.revokeFullSessionsAndPauseGroupsTx(
		txCtx,
		tx,
		lockedUser,
		lockedUser.ID,
		priorRole,
		"GDPR_ERASURE_EXECUTED",
		useradminv1.SessionRevocationReason_SESSION_REVOCATION_REASON_GDPR_ERASURE,
		useradminv1.SessionEndReason_SESSION_END_REASON_GDPR_ERASURE,
		corrID,
		now,
	); err != nil {
		return repository.StoredGdprRequest{}, false, err
	}

	// Also revoke any remaining active sessions (including PRIVACY_ONLY).
	remainingSessions, remErr := s.sessions.RevokeAllUserSessions(txCtx, tx, lockedUser.ID, "GDPR_ERASURE_COMPLETED", now)
	if remErr != nil {
		return repository.StoredGdprRequest{}, false, remErr
	}
	remIDs := make([]uuid.UUID, 0, len(remainingSessions))
	for _, sm := range remainingSessions {
		remIDs = append(remIDs, sm.ID)
	}
	if len(remIDs) > 0 {
		if enqErr := enqueueSessionRevokedEvent(txCtx, s.outbox, tx, s.version, corrID, lockedUser.ID, remIDs, useradminv1.SessionRevocationReason_SESSION_REVOCATION_REASON_GDPR_ERASURE, now); enqErr != nil {
			return repository.StoredGdprRequest{}, false, enqErr
		}
	}

	if _, err := s.cancelOpenPromotionsAndInvitationsTx(txCtx, tx, lockedUser, corrID, now); err != nil {
		return repository.StoredGdprRequest{}, false, err
	}
	if _, err := s.governance.ScrubPromotionNotesForUser(txCtx, tx, lockedUser.ID); err != nil {
		return repository.StoredGdprRequest{}, false, err
	}

	if _, err := s.sessions.ScrubSessionsForErasure(txCtx, tx, lockedUser.ID); err != nil {
		return repository.StoredGdprRequest{}, false, err
	}
	if _, err := s.tokens.DeleteAllAuthTokensForUser(txCtx, tx, lockedUser.ID); err != nil {
		return repository.StoredGdprRequest{}, false, err
	}
	if err := s.mfa.DeleteAllMFACredentials(txCtx, tx, lockedUser.ID); err != nil {
		return repository.StoredGdprRequest{}, false, err
	}
	if err := s.mfa.DeleteAllRecoveryCodes(txCtx, tx, lockedUser.ID); err != nil {
		return repository.StoredGdprRequest{}, false, err
	}
	if _, err := s.gdpr.PurgeUserExportArtifactsForErasure(txCtx, tx, lockedUser.ID, now); err != nil {
		return repository.StoredGdprRequest{}, false, err
	}

	if err := s.erasureKeys.Shred(txCtx, tx, lockedUser.ID, now); err != nil && !errors.Is(err, uacrypto.ErrUserKeyShredded) {
		return repository.StoredGdprRequest{}, false, err
	}

	// Determine whether an Art. 17(3)(e) bounded anti-evasion ban hold applies.
	hasActiveBan, banErr := s.governance.HasActiveBanForUserForUpdate(txCtx, tx, lockedUser.ID)
	if banErr != nil {
		return repository.StoredGdprRequest{}, false, banErr
	}

	finalStatus := domain.GdprRequestStatusCompleted
	var finalHoldBasis *domain.LegalHoldBasis
	if explicitHoldBasis != nil && explicitHoldBasis.IsValid() {
		hb := *explicitHoldBasis
		finalHoldBasis = &hb
		finalStatus = domain.GdprRequestStatusPartiallyRetainedLegalHold
	} else if hasActiveBan || lockedUser.Status == domain.AccountStatusBanned {
		hb := domain.LegalHoldBasisArt173EAbusePrevention
		finalHoldBasis = &hb
		finalStatus = domain.GdprRequestStatusPartiallyRetainedLegalHold
	}

	var retentionUntil *time.Time
	if hasActiveBan {
		exp := now.Add(s.banHoldRetentionDuration())
		if explicitRetentionUntil != nil {
			exp = explicitRetentionUntil.UTC()
		}
		if !exp.After(now) || exp.After(now.Add(1095*24*time.Hour)) {
			return repository.StoredGdprRequest{}, false, fmt.Errorf("%w: Art. 17(3)(e) ban retention expiry must be in (now, now+1095d]", domain.ErrInvalidArgument)
		}
		if _, setErr := s.governance.SetActiveBanRetentionExpiry(txCtx, tx, lockedUser.ID, exp); setErr != nil {
			return repository.StoredGdprRequest{}, false, setErr
		}
		retentionUntil = &exp
	}

	randEmailBidx := make([]byte, 48)
	if _, err := rand.Read(randEmailBidx); err != nil {
		return repository.StoredGdprRequest{}, false, fmt.Errorf("generate random email_bidx tombstone: %w", err)
	}
	tombstoneEmailEnc, err := makeTombstoneEncryptedBytes("DELETED_EMAIL", lockedUser.ID)
	if err != nil {
		return repository.StoredGdprRequest{}, false, err
	}
	tombstoneDisplayEnc, err := makeTombstoneEncryptedBytes("DELETED_DISPLAY", lockedUser.ID)
	if err != nil {
		return repository.StoredGdprRequest{}, false, err
	}
	tombstonePassEnc, err := s.passwords.SealTombstonePassword(txCtx, lockedUser.ID)
	if err != nil {
		return repository.StoredGdprRequest{}, false, fmt.Errorf("seal deleted tombstone password: %w", err)
	}

	userTr, err := s.users.SealDeletedUserTombstone(
		txCtx,
		tx,
		lockedUser.ID,
		tombstoneEmailEnc,
		randEmailBidx,
		tombstoneDisplayEnc,
		tombstonePassEnc,
		now,
	)
	if err != nil {
		return repository.StoredGdprRequest{}, false, err
	}

	if _, scrubErr := s.gdpr.ScrubUserGdprRequestsForErasure(txCtx, tx, lockedUser.ID, req.ID, "SUPERSEDED_BY_ART_17_ERASURE", now); scrubErr != nil {
		return repository.StoredGdprRequest{}, false, scrubErr
	}

	req.Status = finalStatus
	req.LegalHoldBasis = finalHoldBasis
	req.ResolvedByAdminID = resolvedByAdminID
	req.ResolutionReason = resolutionReason
	req.UserStatementEnc = nil
	req.CompletedAt = &now
	req.UpdatedAt = now
	updatedReq, err := s.gdpr.UpdateGdprRequest(txCtx, tx, req)
	if err != nil {
		return repository.StoredGdprRequest{}, false, err
	}

	acks, err := s.gdpr.SeedRecipientAcknowledgments(txCtx, tx, updatedReq.ID, CanonicalGdprRecipientServices, now)
	if err != nil {
		return repository.StoredGdprRequest{}, false, err
	}
	updatedReq.RecipientAcknowledgments = acks

	actorUserID := &lockedUser.ID
	actorRole := priorRole
	if resolvedByAdminID != nil && !resolvedByAdminID.IsNil() {
		actorUserID = resolvedByAdminID
		actorRole = domain.RoleSystemAdmin
	}

	legalHoldCode := "NONE"
	if finalHoldBasis != nil {
		legalHoldCode = finalHoldBasis.String()
	}
	meta := map[string]any{
		"request_id":         updatedReq.ID.String(),
		"request_type":       domain.GdprRequestTypeErasure.String(),
		"status":             finalStatus.String(),
		"prior_role":         priorRole.String(),
		"key_status":         domain.ErasureKeyStatusShredded.String(),
		"legal_hold_applied": finalHoldBasis != nil,
		"legal_hold_basis":   legalHoldCode,
	}
	if retentionUntil != nil {
		meta["ban_retention_expires_at"] = retentionUntil.UTC().Format(time.RFC3339Nano)
	}

	userUUID := lockedUser.ID.UUID()
	if auditErr := recordAudit(txCtx, s.audit, tx, domain.AuditEntry{
		ActorUserID:    actorUserID,
		ActorRole:      &actorRole,
		Action:         "USER_GDPR_ERASURE_COMPLETED",
		TargetType:     "user",
		TargetID:       &userUUID,
		CorrelationID:  corrID,
		ServiceVersion: s.version,
		OldState:       userTr.Old.ToAuditMap(),
		NewState:       userTr.New.ToAuditMap(),
		Metadata:       meta,
	}); auditErr != nil {
		return repository.StoredGdprRequest{}, false, auditErr
	}

	protoHold := useradminv1.LegalHoldBasis_LEGAL_HOLD_BASIS_UNSPECIFIED
	if finalHoldBasis != nil {
		protoHold = domainLegalHoldBasisToProto(*finalHoldBasis)
	}
	if enqErr := enqueueDomainEvent(txCtx, s.outbox, tx, SubjectUserGdprErasureCompleted, s.version, corrID, now, &useradminv1.UserGdprErasureCompletedEvent{
		RequestId:      &commonv1.Uuid{Value: updatedReq.ID.String()},
		UserId:         &commonv1.Uuid{Value: lockedUser.ID.String()},
		PriorRole:      domainRoleToProto(priorRole),
		LegalHoldBasis: protoHold,
		ErasedAt:       timestamppb.New(now),
	}); enqErr != nil {
		return repository.StoredGdprRequest{}, false, enqErr
	}

	return updatedReq, retentionUntil != nil, nil
}

func (s *GdprService) ensureNotSoleActiveSystemAdminTx(txCtx context.Context, tx repository.DBTX, lockedUser repository.StoredUser) error {
	if lockedUser.Role != domain.RoleSystemAdmin {
		return nil
	}
	admins, err := s.users.LockActiveUsersByRole(txCtx, tx, domain.RoleSystemAdmin)
	if err != nil {
		return err
	}
	otherActive := 0
	for _, id := range admins {
		if id != lockedUser.ID {
			otherActive++
		}
	}
	if otherActive == 0 {
		return fmt.Errorf("%w: sole remaining active SYSTEM_ADMIN cannot be erased under GDPR Art. 17(3)(b)", domain.ErrFailedPrecondition)
	}
	return nil
}

func (s *GdprService) revokeFullSessionsAndPauseGroupsTx(
	txCtx context.Context,
	tx repository.DBTX,
	target repository.StoredUser,
	actorUserID uuid.UserID,
	actorRole domain.Role,
	reasonCode string,
	revReason useradminv1.SessionRevocationReason,
	endReason useradminv1.SessionEndReason,
	corrID uuid.CorrelationID,
	now time.Time,
) ([]uuid.GroupID, int32, bool, error) {
	summaries, err := s.sessions.RevokeUserSessionsByScope(txCtx, tx, target.ID, domain.SessionScopeFull, reasonCode, now)
	if err != nil {
		return nil, 0, false, err
	}
	allIDs := make([]uuid.UUID, 0, len(summaries))
	for _, sm := range summaries {
		allIDs = append(allIDs, sm.ID)
	}
	if enqErr := enqueueSessionRevokedEvent(txCtx, s.outbox, tx, s.version, corrID, target.ID, allIDs, revReason, now); enqErr != nil {
		return nil, 0, false, enqErr
	}

	revokedFull := len(allIDs) > 0
	if revokedFull {
		remaining, cntErr := s.sessions.CountActivePresenceByRole(txCtx, tx, target.Role, now.Add(-s.presenceTTL()), now)
		if cntErr != nil {
			return nil, 0, false, cntErr
		}
		for _, sid := range allIDs {
			if enqErr := enqueueSessionEndedEvent(txCtx, s.outbox, tx, s.version, corrID, sid, target.ID, target.Role, endReason, remaining, now); enqErr != nil {
				return nil, 0, false, enqErr
			}
		}
	}

	var pausedGroupIDs []uuid.GroupID
	if target.Role == domain.RoleGameMaster {
		transitions, pauseErr := s.groups.PauseActiveGroupsForGM(txCtx, tx, target.ID, now)
		if pauseErr != nil {
			return nil, 0, false, pauseErr
		}
		pausedGroupIDs = make([]uuid.GroupID, 0, len(transitions))
		for _, gTr := range transitions {
			gid := gTr.Group.ID
			pausedGroupIDs = append(pausedGroupIDs, gid)
			targetUUID := gid.UUID()
			if auditErr := recordAudit(txCtx, s.audit, tx, domain.AuditEntry{
				ActorUserID:    &actorUserID,
				ActorRole:      &actorRole,
				Action:         "GROUP_PAUSED_NO_GM",
				TargetType:     "group",
				TargetID:       &targetUUID,
				GroupID:        &gid,
				CorrelationID:  corrID,
				ServiceVersion: s.version,
				OldState:       gTr.Old.ToAuditMap(),
				NewState:       gTr.New.ToAuditMap(),
				Metadata: map[string]any{
					"group_id":              gid.String(),
					"former_game_master_id": target.ID.String(),
					"reason_code":           reasonCode,
				},
			}); auditErr != nil {
				return nil, 0, false, auditErr
			}
			if enqErr := enqueueGroupDomainEvent(txCtx, s.outbox, tx, SubjectGroupPausedNoGM, s.version, gid, corrID, now, &useradminv1.GroupPausedNoGmEvent{
				GroupId:            &commonv1.Uuid{Value: gid.String()},
				FormerGameMasterId: &commonv1.Uuid{Value: target.ID.String()},
			}); enqErr != nil {
				return nil, 0, false, enqErr
			}
		}
	}

	return pausedGroupIDs, clampInt64ToInt32(int64(len(allIDs))), revokedFull, nil
}

func (s *GdprService) cancelOpenPromotionsAndInvitationsTx(
	txCtx context.Context,
	tx repository.DBTX,
	target repository.StoredUser,
	corrID uuid.CorrelationID,
	now time.Time,
) (int, error) {
	var cancelledCount int
	if target.Role == domain.RoleGameMaster {
		incoming, err := s.governance.CancelPendingPromotionsForTargetGM(txCtx, tx, target.ID, now)
		if err != nil {
			return 0, err
		}
		cancelledCount += len(incoming)
		if enqErr := s.enqueuePromotionCancellationsTx(txCtx, tx, incoming, corrID, now); enqErr != nil {
			return 0, enqErr
		}
	}
	outgoing, err := s.governance.CancelPendingPromotionsForRequester(txCtx, tx, target.ID, now)
	if err != nil {
		return 0, err
	}
	cancelledCount += len(outgoing)
	if enqErr := s.enqueuePromotionCancellationsTx(txCtx, tx, outgoing, corrID, now); enqErr != nil {
		return 0, enqErr
	}
	if _, invErr := s.groups.CancelPendingInvitationsForUser(txCtx, tx, target.ID); invErr != nil {
		return 0, invErr
	}
	return cancelledCount, nil
}

func (s *GdprService) enqueuePromotionCancellationsTx(
	txCtx context.Context,
	tx repository.DBTX,
	transitions []repository.GmPromotionTransition,
	corrID uuid.CorrelationID,
	now time.Time,
) error {
	for _, tr := range transitions {
		if err := enqueueDomainEvent(txCtx, s.outbox, tx, SubjectUserGmPromotionCanceled, s.version, corrID, now, &useradminv1.UserGmPromotionCancelledEvent{
			RequestId:       &commonv1.Uuid{Value: tr.Request.ID.String()},
			RequesterUserId: &commonv1.Uuid{Value: tr.Request.RequesterUserID.String()},
			TargetGmUserId:  &commonv1.Uuid{Value: tr.Request.TargetGMUserID.String()},
		}); err != nil {
			return err
		}
	}
	return nil
}

func makeTombstoneEncryptedBytes(prefix string, userID uuid.UserID) ([]byte, error) {
	rnd := make([]byte, 16)
	if _, err := rand.Read(rnd); err != nil {
		return nil, fmt.Errorf("generate tombstone bytes: %w", err)
	}
	return []byte(prefix + ":" + userID.String() + ":" + hex.EncodeToString(rnd)), nil
}
