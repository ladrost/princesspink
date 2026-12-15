// SPDX-License-Identifier: BSD-3-Clause

package transport

import (
	"context"
	"fmt"
	"strings"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	commonv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/common/v1"
	useradminv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/useradmin/v1"
	"github.com/ladrost/princesspink/libs/uuid"
	"github.com/ladrost/princesspink/services/user-admin/internal/domain"
	"github.com/ladrost/princesspink/services/user-admin/internal/service"
)

// gdprHandler adapts [*service.GdprService] to [useradminv1.GdprServiceServer].
type gdprHandler struct {
	useradminv1.UnimplementedGdprServiceServer
	svc *service.GdprService
}

var _ useradminv1.GdprServiceServer = (*gdprHandler)(nil)

// NewGdprHandler constructs a [useradminv1.GdprServiceServer] delegating to svc.
func NewGdprHandler(svc *service.GdprService) (useradminv1.GdprServiceServer, error) {
	if svc == nil {
		return nil, fmt.Errorf("%w: GdprService must not be nil", domain.ErrInvalidArgument)
	}
	return &gdprHandler{svc: svc}, nil
}

// ListConsents implements [useradminv1.GdprServiceServer].
func (h *gdprHandler) ListConsents(ctx context.Context, req *useradminv1.ListConsentsRequest) (*useradminv1.ListConsentsResponse, error) {
	actor, targetID, err := parseActorWithOptionalTargetUser(ctx, req)
	if err != nil {
		return nil, err
	}

	out, err := h.svc.ListConsents(ctx, service.ListConsentsInput{
		Actor:        actor,
		TargetUserID: targetID,
	})
	if err != nil {
		return nil, ToGRPCError(err)
	}

	return &useradminv1.ListConsentsResponse{
		EffectiveConsents: consentRecordsToProto(out.EffectiveConsents),
		History:           consentRecordsToProto(out.History),
		ServiceVersion:    out.ServiceVersion,
	}, nil
}

// UpdateConsent implements [useradminv1.GdprServiceServer].
func (h *gdprHandler) UpdateConsent(ctx context.Context, req *useradminv1.UpdateConsentRequest) (*useradminv1.UpdateConsentResponse, error) {
	actor, err := requireActorFromRequest(ctx, req)
	if err != nil {
		return nil, err
	}

	purpose, err := consentPurposeFromProto(req.GetPurpose())
	if err != nil {
		return nil, ToGRPCError(err)
	}
	source, err := consentSourceFromProto(req.GetSource())
	if err != nil {
		return nil, ToGRPCError(err)
	}

	out, err := h.svc.UpdateConsent(ctx, service.UpdateConsentInput{
		Actor:               actor,
		Purpose:             purpose,
		Granted:             req.GetGranted(),
		PolicyVersion:       req.GetPolicyVersion(),
		PolicyContentSHA384: req.GetPolicyContentSha384(),
		Source:              source,
	})
	if err != nil {
		return nil, ToGRPCError(err)
	}

	return &useradminv1.UpdateConsentResponse{
		Consent:        consentRecordToProto(out.Consent),
		ServiceVersion: out.ServiceVersion,
	}, nil
}

// AcknowledgePrivacyPolicy implements [useradminv1.GdprServiceServer].
func (h *gdprHandler) AcknowledgePrivacyPolicy(
	ctx context.Context,
	req *useradminv1.AcknowledgePrivacyPolicyRequest,
) (*useradminv1.AcknowledgePrivacyPolicyResponse, error) {
	actor, err := requireActorFromRequest(ctx, req)
	if err != nil {
		return nil, err
	}

	source, err := consentSourceFromProto(req.GetSource())
	if err != nil {
		return nil, ToGRPCError(err)
	}

	out, err := h.svc.AcknowledgePrivacyPolicy(ctx, service.AcknowledgePrivacyPolicyInput{
		Actor:               actor,
		PolicyVersion:       req.GetPolicyVersion(),
		PolicyContentSHA384: req.GetPolicyContentSha384(),
		Source:              source,
	})
	if err != nil {
		return nil, ToGRPCError(err)
	}

	return &useradminv1.AcknowledgePrivacyPolicyResponse{
		Consent:        consentRecordToProto(out.Consent),
		ServiceVersion: out.ServiceVersion,
	}, nil
}

// RequestDataExport implements [useradminv1.GdprServiceServer].
func (h *gdprHandler) RequestDataExport(ctx context.Context, req *useradminv1.RequestDataExportRequest) (*useradminv1.RequestDataExportResponse, error) {
	actor, err := requireActorFromRequest(ctx, req)
	if err != nil {
		return nil, err
	}

	var curPassword *string
	if raw := req.GetCurrentPassword(); raw != "" {
		curPassword = &raw
	}
	var totpCode *string
	if req.TotpCode != nil {
		totpCode = req.TotpCode
	}

	out, err := h.svc.RequestDataExport(ctx, service.RequestDataExportInput{
		Actor:           actor,
		CurrentPassword: curPassword,
		TOTPCode:        totpCode,
	})
	if err != nil {
		return nil, ToGRPCError(err)
	}

	art := out.Artifact
	return &useradminv1.RequestDataExportResponse{
		Request:        gdprRequestToProto(out.Request),
		ExportStatus:   dataExportStatusToProto(out.Request, &art, out.Artifact.GeneratedAt),
		ServiceVersion: out.ServiceVersion,
	}, nil
}

// GetDataExportStatus implements [useradminv1.GdprServiceServer].
func (h *gdprHandler) GetDataExportStatus(ctx context.Context, req *useradminv1.GetDataExportStatusRequest) (*useradminv1.GetDataExportStatusResponse, error) {
	actor, reqID, err := parseActorWithRequiredRequestID(ctx, req)
	if err != nil {
		return nil, err
	}

	out, err := h.svc.GetDataExportStatus(ctx, service.GetDataExportStatusInput{
		Actor:     actor,
		RequestID: reqID,
	})
	if err != nil {
		return nil, ToGRPCError(err)
	}

	return &useradminv1.GetDataExportStatusResponse{
		ExportStatus:   dataExportStatusToProto(out.Request, out.Artifact, resolveEvaluatedAt(out.EvaluatedAt)),
		ServiceVersion: out.ServiceVersion,
	}, nil
}

// DownloadDataExport implements [useradminv1.GdprServiceServer].
func (h *gdprHandler) DownloadDataExport(ctx context.Context, req *useradminv1.DownloadDataExportRequest) (*useradminv1.DownloadDataExportResponse, error) {
	actor, reqID, err := parseActorWithRequiredRequestID(ctx, req)
	if err != nil {
		return nil, err
	}

	out, err := h.svc.DownloadDataExport(ctx, service.DownloadDataExportInput{
		Actor:     actor,
		RequestID: reqID,
	})
	if err != nil {
		return nil, ToGRPCError(err)
	}

	art := out.Artifact
	statusReq := domain.GdprRequest{
		ID:     art.RequestID,
		UserID: art.UserID,
		Status: domain.GdprRequestStatusCompleted,
	}
	nowTS := art.GeneratedAt
	if art.DownloadedAt != nil {
		nowTS = *art.DownloadedAt
	}

	return &useradminv1.DownloadDataExportResponse{
		ExportStatus:      dataExportStatusToProto(statusReq, &art, nowTS),
		PayloadJson:       out.PayloadJSON,
		ContentType:       "application/json; charset=utf-8",
		SuggestedFilename: fmt.Sprintf("princesspink-gdpr-export-%s.json", reqID.String()),
		ServiceVersion:    out.ServiceVersion,
	}, nil
}

// RequestAccountErasure implements [useradminv1.GdprServiceServer].
func (h *gdprHandler) RequestAccountErasure(
	ctx context.Context,
	req *useradminv1.RequestAccountErasureRequest,
) (*useradminv1.RequestAccountErasureResponse, error) {
	actor, err := requireActorFromRequest(ctx, req)
	if err != nil {
		return nil, err
	}

	out, err := h.svc.RequestAccountErasure(ctx, service.RequestAccountErasureInput{
		Actor:                       actor,
		CurrentPassword:             req.GetCurrentPassword(),
		TOTPCode:                    req.TotpCode,
		ConfirmIrreversible:         req.GetConfirmIrreversible(),
		ExecuteImmediatelyIfAllowed: req.GetExecuteImmediatelyIfAllowed(),
	})
	if err != nil {
		return nil, ToGRPCError(err)
	}

	pausedProto := make([]*commonv1.Uuid, 0, len(out.PausedGroupIDs))
	for _, gid := range out.PausedGroupIDs {
		pausedProto = append(pausedProto, &commonv1.Uuid{Value: gid.String()})
	}

	return &useradminv1.RequestAccountErasureResponse{
		Request:             gdprRequestToProto(out.Request),
		AccountStatus:       AccountStatusToProto(out.AccountStatus),
		PausedGroupIds:      pausedProto,
		RevokedSessionCount: out.RevokedSessionCount,
		ServiceVersion:      out.ServiceVersion,
	}, nil
}

// CancelAccountErasure implements [useradminv1.GdprServiceServer].
func (h *gdprHandler) CancelAccountErasure(
	ctx context.Context,
	req *useradminv1.CancelAccountErasureRequest,
) (*useradminv1.CancelAccountErasureResponse, error) {
	actor, err := requireActorFromRequest(ctx, req)
	if err != nil {
		return nil, err
	}

	var reqIDPtr *uuid.UUID
	if req.GetRequestId() != nil {
		parsed, parseErr := uuid.ParseNonNil(strings.TrimSpace(req.GetRequestId().GetValue()))
		if parseErr != nil {
			return nil, ToGRPCError(fmt.Errorf("%w: invalid request_id", domain.ErrInvalidArgument))
		}
		reqIDPtr = &parsed
	}

	out, err := h.svc.CancelAccountErasure(ctx, service.CancelAccountErasureInput{
		Actor:     actor,
		RequestID: reqIDPtr,
	})
	if err != nil {
		return nil, ToGRPCError(err)
	}

	return &useradminv1.CancelAccountErasureResponse{
		Request:        gdprRequestToProto(out.Request),
		AccountStatus:  AccountStatusToProto(out.AccountStatus),
		ServiceVersion: out.ServiceVersion,
	}, nil
}

// ExecuteScheduledErasure implements [useradminv1.GdprServiceServer].
func (h *gdprHandler) ExecuteScheduledErasure(
	ctx context.Context,
	req *useradminv1.ExecuteScheduledErasureRequest,
) (*useradminv1.ExecuteScheduledErasureResponse, error) {
	actorPtr, corrID, err := parseOptionalActorAndCorrelation(ctx, req)
	if err != nil {
		return nil, err
	}
	reqID, err := uuid.ParseNonNil(strings.TrimSpace(req.GetRequestId().GetValue()))
	if err != nil {
		return nil, ToGRPCError(fmt.Errorf("%w: invalid request_id", domain.ErrInvalidArgument))
	}

	out, err := h.svc.ExecuteScheduledErasure(ctx, service.ExecuteScheduledErasureInput{
		Actor:         actorPtr,
		RequestID:     reqID,
		CorrelationID: corrID,
	})
	if err != nil {
		return nil, ToGRPCError(err)
	}

	return &useradminv1.ExecuteScheduledErasureResponse{
		Request:        gdprRequestToProto(out.Request),
		AccountStatus:  AccountStatusToProto(out.AccountStatus),
		ErasedAt:       timestamppb.New(out.ErasedAt.UTC()),
		ServiceVersion: out.ServiceVersion,
	}, nil
}

// RecordRecipientErasureAck implements [useradminv1.GdprServiceServer].
func (h *gdprHandler) RecordRecipientErasureAck(
	ctx context.Context,
	req *useradminv1.RecordRecipientErasureAckRequest,
) (*useradminv1.RecordRecipientErasureAckResponse, error) {
	if req == nil {
		return nil, ToGRPCError(fmt.Errorf("%w: request must not be nil", domain.ErrInvalidArgument))
	}
	corrID, err := requireCorrelationFromRequest(ctx, req)
	if err != nil {
		return nil, err
	}
	reqID, err := uuid.ParseNonNil(strings.TrimSpace(req.GetRequestId().GetValue()))
	if err != nil {
		return nil, ToGRPCError(fmt.Errorf("%w: invalid request_id", domain.ErrInvalidArgument))
	}
	userID, err := uuid.ParseUserID(strings.TrimSpace(req.GetUserId().GetValue()))
	if err != nil {
		return nil, ToGRPCError(fmt.Errorf("%w: invalid user_id", domain.ErrInvalidArgument))
	}
	ackStatus, err := gdprRecipientAckStatusFromProto(req.GetStatus())
	if err != nil {
		return nil, ToGRPCError(err)
	}

	out, err := h.svc.RecordRecipientErasureAck(ctx, service.RecordRecipientErasureAckInput{
		RequestID:               reqID,
		UserID:                  userID,
		RecipientService:        req.GetRecipientService(),
		Status:                  ackStatus,
		RecipientServiceVersion: req.GetRecipientServiceVersion(),
		CorrelationID:           corrID,
	})
	if err != nil {
		return nil, ToGRPCError(err)
	}

	pbAck := &useradminv1.GdprRecipientAcknowledgment{
		RecipientService: out.Acknowledgment.RecipientService,
		Status:           gdprRecipientAckStatusToProto(out.Acknowledgment.Status),
		ServiceVersion:   out.Acknowledgment.ServiceVersion,
		UpdatedAt:        timestamppb.New(out.Acknowledgment.UpdatedAt.UTC()),
	}
	if out.Acknowledgment.AcknowledgedAt != nil {
		pbAck.AcknowledgedAt = timestamppb.New(out.Acknowledgment.AcknowledgedAt.UTC())
	}

	return &useradminv1.RecordRecipientErasureAckResponse{
		Acknowledgment: pbAck,
		ServiceVersion: out.ServiceVersion,
	}, nil
}

// RestrictProcessing implements [useradminv1.GdprServiceServer].
func (h *gdprHandler) RestrictProcessing(
	ctx context.Context,
	req *useradminv1.RestrictProcessingRequest,
) (*useradminv1.RestrictProcessingResponse, error) {
	actor, ground, err := parseRestrictProcessingArgs(ctx, req)
	if err != nil {
		return nil, err
	}

	out, err := h.svc.RestrictProcessing(ctx, service.RestrictProcessingInput{
		Actor:     actor,
		Ground:    ground,
		Statement: req.GetStatement(),
	})
	if err != nil {
		return nil, ToGRPCError(err)
	}

	pausedProto := make([]*commonv1.Uuid, 0, len(out.PausedGroupIDs))
	for _, gid := range out.PausedGroupIDs {
		pausedProto = append(pausedProto, &commonv1.Uuid{Value: gid.String()})
	}

	return &useradminv1.RestrictProcessingResponse{
		Request:             gdprRequestToProto(out.Request),
		AccountStatus:       AccountStatusToProto(out.AccountStatus),
		PausedGroupIds:      pausedProto,
		RevokedSessionCount: out.RevokedSessionCount,
		ServiceVersion:      out.ServiceVersion,
	}, nil
}

func parseRestrictProcessingArgs(
	ctx context.Context,
	req *useradminv1.RestrictProcessingRequest,
) (service.Actor, domain.ProcessingRestrictionGround, error) {
	actor, err := requireActorFromRequest(ctx, req)
	if err != nil {
		return service.Actor{}, "", err
	}
	ground, err := processingRestrictionGroundFromProto(req.GetGround())
	if err != nil {
		return service.Actor{}, "", ToGRPCError(err)
	}
	return actor, ground, nil
}

// LiftProcessingRestriction implements [useradminv1.GdprServiceServer].
func (h *gdprHandler) LiftProcessingRestriction(
	ctx context.Context,
	req *useradminv1.LiftProcessingRestrictionRequest,
) (*useradminv1.LiftProcessingRestrictionResponse, error) {
	actor, targetID, err := parseActorWithOptionalTargetUser(ctx, req)
	if err != nil {
		return nil, err
	}

	out, err := h.svc.LiftProcessingRestriction(ctx, service.LiftProcessingRestrictionInput{
		Actor:                actor,
		TargetUserID:         targetID,
		PriorNoticeRationale: req.GetPriorNoticeRationale(),
	})
	if err != nil {
		return nil, ToGRPCError(err)
	}

	resp := &useradminv1.LiftProcessingRestrictionResponse{
		UserId:         &commonv1.Uuid{Value: out.UserID.String()},
		AccountStatus:  AccountStatusToProto(out.AccountStatus),
		LiftedAt:       timestamppb.New(out.LiftedAt.UTC()),
		ServiceVersion: out.ServiceVersion,
	}
	if out.Request != nil {
		resp.Request = gdprRequestToProto(*out.Request)
	}
	return resp, nil
}

// SubmitProcessingObjection implements [useradminv1.GdprServiceServer].
func (h *gdprHandler) SubmitProcessingObjection(
	ctx context.Context,
	req *useradminv1.SubmitProcessingObjectionRequest,
) (*useradminv1.SubmitProcessingObjectionResponse, error) {
	actor, scope, err := parseObjectionArgs(ctx, req)
	if err != nil {
		return nil, err
	}

	out, err := h.svc.SubmitProcessingObjection(ctx, service.SubmitProcessingObjectionInput{
		Actor:                     actor,
		Scope:                     scope,
		Statement:                 req.GetStatement(),
		RequestInterimRestriction: req.GetRequestInterimRestriction(),
	})
	if err != nil {
		return nil, ToGRPCError(err)
	}

	return &useradminv1.SubmitProcessingObjectionResponse{
		Request:        gdprRequestToProto(out.Request),
		AccountStatus:  AccountStatusToProto(out.AccountStatus),
		ServiceVersion: out.ServiceVersion,
	}, nil
}

func parseObjectionArgs(
	ctx context.Context,
	req *useradminv1.SubmitProcessingObjectionRequest,
) (service.Actor, domain.ObjectionScope, error) {
	actor, err := requireActorFromRequest(ctx, req)
	if err != nil {
		return service.Actor{}, "", err
	}
	scope, err := objectionScopeFromProto(req.GetObjectionScope())
	if err != nil {
		return service.Actor{}, "", ToGRPCError(err)
	}
	return actor, scope, nil
}

// RequestRectificationReview implements [useradminv1.GdprServiceServer].
func (h *gdprHandler) RequestRectificationReview(
	ctx context.Context,
	req *useradminv1.RequestRectificationReviewRequest,
) (*useradminv1.RequestRectificationReviewResponse, error) {
	actor, err := requireActorFromRequest(ctx, req)
	if err != nil {
		return nil, err
	}

	out, err := h.svc.RequestRectificationReview(ctx, service.RequestRectificationReviewInput{
		Actor:                     actor,
		ContestedField:            req.GetContestedField(),
		Statement:                 req.GetStatement(),
		RequestInterimRestriction: req.GetRequestInterimRestriction(),
	})
	if err != nil {
		return nil, ToGRPCError(err)
	}

	return &useradminv1.RequestRectificationReviewResponse{
		Request:        gdprRequestToProto(out.Request),
		AccountStatus:  AccountStatusToProto(out.AccountStatus),
		ServiceVersion: out.ServiceVersion,
	}, nil
}

// ListGdprRequests implements [useradminv1.GdprServiceServer].
func (h *gdprHandler) ListGdprRequests(
	ctx context.Context,
	req *useradminv1.ListGdprRequestsRequest,
) (*useradminv1.ListGdprRequestsResponse, error) {
	actor, err := requireActorFromRequest(ctx, req)
	if err != nil {
		return nil, err
	}
	typeFilter, err := optionalGdprRequestTypeFromProto(req.GetRequestTypeFilter())
	if err != nil {
		return nil, ToGRPCError(err)
	}
	statusFilter, err := optionalGdprRequestStatusFromProto(req.GetStatusFilter())
	if err != nil {
		return nil, ToGRPCError(err)
	}
	limit, cursor, err := parseGdprPageRequest(req.GetPage())
	if err != nil {
		return nil, ToGRPCError(err)
	}

	out, err := h.svc.ListGdprRequests(ctx, service.ListGdprRequestsInput{
		Actor:             actor,
		RequestTypeFilter: typeFilter,
		StatusFilter:      statusFilter,
		Cursor:            cursor,
		Limit:             limit,
	})
	if err != nil {
		return nil, ToGRPCError(err)
	}

	pbReqs := make([]*useradminv1.GdprRequest, 0, len(out.Requests))
	for _, r := range out.Requests {
		pbReqs = append(pbReqs, gdprRequestToProto(r))
	}
	nextCursor := ""
	if out.NextCursor != nil {
		nextCursor = out.NextCursor.String()
	}

	return &useradminv1.ListGdprRequestsResponse{
		Requests: pbReqs,
		PageInfo: &commonv1.PageInfo{
			NextCursor: nextCursor,
			HasMore:    out.HasMore,
		},
		ServiceVersion: out.ServiceVersion,
	}, nil
}

// GetGdprRequest implements [useradminv1.GdprServiceServer].
func (h *gdprHandler) GetGdprRequest(
	ctx context.Context,
	req *useradminv1.GetGdprRequestRequest,
) (*useradminv1.GetGdprRequestResponse, error) {
	actor, reqID, err := parseActorWithRequiredRequestID(ctx, req)
	if err != nil {
		return nil, err
	}

	out, err := h.svc.GetGdprRequest(ctx, service.GetGdprRequestInput{
		Actor:     actor,
		RequestID: reqID,
	})
	if err != nil {
		return nil, ToGRPCError(err)
	}

	resp := &useradminv1.GetGdprRequestResponse{
		Request:        gdprRequestToProto(out.Request),
		ServiceVersion: out.ServiceVersion,
	}
	if out.ExportArtifact != nil || out.Request.Type == domain.GdprRequestTypeAccessExport {
		resp.ExportStatus = dataExportStatusToProto(out.Request, out.ExportArtifact, resolveEvaluatedAt(out.EvaluatedAt))
	}
	return resp, nil
}

// AdminListGdprRequests implements [useradminv1.GdprServiceServer].
func (h *gdprHandler) AdminListGdprRequests(
	ctx context.Context,
	req *useradminv1.AdminListGdprRequestsRequest,
) (*useradminv1.AdminListGdprRequestsResponse, error) {
	actor, targetID, err := parseActorWithOptionalTargetUser(ctx, req)
	if err != nil {
		return nil, err
	}
	typeFilter, err := optionalGdprRequestTypeFromProto(req.GetRequestTypeFilter())
	if err != nil {
		return nil, ToGRPCError(err)
	}
	statusFilter, err := optionalGdprRequestStatusFromProto(req.GetStatusFilter())
	if err != nil {
		return nil, ToGRPCError(err)
	}
	limit, cursor, err := parseGdprPageRequest(req.GetPage())
	if err != nil {
		return nil, ToGRPCError(err)
	}

	out, err := h.svc.AdminListGdprRequests(ctx, service.AdminListGdprRequestsInput{
		Actor:             actor,
		TargetUserID:      targetID,
		RequestTypeFilter: typeFilter,
		StatusFilter:      statusFilter,
		OverdueOnly:       req.GetOverdueOnly(),
		Cursor:            cursor,
		Limit:             limit,
	})
	if err != nil {
		return nil, ToGRPCError(err)
	}

	pbReqs := make([]*useradminv1.GdprRequest, 0, len(out.Requests))
	for _, r := range out.Requests {
		pbReqs = append(pbReqs, gdprRequestToProto(r))
	}
	nextCursor := ""
	if out.NextCursor != nil {
		nextCursor = out.NextCursor.String()
	}

	return &useradminv1.AdminListGdprRequestsResponse{
		Requests: pbReqs,
		PageInfo: &commonv1.PageInfo{
			NextCursor: nextCursor,
			HasMore:    out.HasMore,
		},
		ServiceVersion: out.ServiceVersion,
	}, nil
}

// AdminExtendGdprDeadline implements [useradminv1.GdprServiceServer].
func (h *gdprHandler) AdminExtendGdprDeadline(
	ctx context.Context,
	req *useradminv1.AdminExtendGdprDeadlineRequest,
) (*useradminv1.AdminExtendGdprDeadlineResponse, error) {
	actor, reqID, err := parseActorWithRequiredRequestID(ctx, req)
	if err != nil {
		return nil, err
	}
	extTS := req.GetExtendedDueAt()
	if extTS == nil || errInvalidTimestamp(extTS) {
		return nil, ToGRPCError(fmt.Errorf("%w: extended_due_at is required", domain.ErrInvalidArgument))
	}

	out, err := h.svc.AdminExtendGdprDeadline(ctx, service.AdminExtendGdprDeadlineInput{
		Actor:         actor,
		RequestID:     reqID,
		ExtendedDueAt: extTS.AsTime().UTC(),
		Rationale:     req.GetRationale(),
	})
	if err != nil {
		return nil, ToGRPCError(err)
	}

	return &useradminv1.AdminExtendGdprDeadlineResponse{
		Request:        gdprRequestToProto(out.Request),
		ServiceVersion: out.ServiceVersion,
	}, nil
}

// AdminResolveGdprRequest implements [useradminv1.GdprServiceServer].
func (h *gdprHandler) AdminResolveGdprRequest(
	ctx context.Context,
	req *useradminv1.AdminResolveGdprRequestRequest,
) (*useradminv1.AdminResolveGdprRequestResponse, error) {
	actor, reqID, err := parseActorWithRequiredRequestID(ctx, req)
	if err != nil {
		return nil, err
	}
	statusPtr, err := optionalGdprRequestStatusFromProto(req.GetResolutionStatus())
	if err != nil {
		return nil, ToGRPCError(err)
	}
	if statusPtr == nil {
		return nil, ToGRPCError(fmt.Errorf("%w: resolution_status is required", domain.ErrInvalidArgument))
	}
	holdPtr, err := optionalLegalHoldBasisFromProto(req.GetLegalHoldBasis())
	if err != nil {
		return nil, ToGRPCError(err)
	}
	var retExp *time.Time
	if ts := req.GetRetentionExpiresAt(); ts != nil {
		if errInvalidTimestamp(ts) {
			return nil, ToGRPCError(fmt.Errorf("%w: invalid retention_expires_at", domain.ErrInvalidArgument))
		}
		t := ts.AsTime().UTC()
		retExp = &t
	}

	out, err := h.svc.AdminResolveGdprRequest(ctx, service.AdminResolveGdprRequestInput{
		Actor:              actor,
		RequestID:          reqID,
		ResolutionStatus:   *statusPtr,
		LegalHoldBasis:     holdPtr,
		RetentionExpiresAt: retExp,
		Rationale:          req.GetRationale(),
	})
	if err != nil {
		return nil, ToGRPCError(err)
	}

	return &useradminv1.AdminResolveGdprRequestResponse{
		Request:        gdprRequestToProto(out.Request),
		ServiceVersion: out.ServiceVersion,
	}, nil
}

// AdminFulfillBannedUserDsr implements [useradminv1.GdprServiceServer].
func (h *gdprHandler) AdminFulfillBannedUserDsr(
	ctx context.Context,
	req *useradminv1.AdminFulfillBannedUserDsrRequest,
) (*useradminv1.AdminFulfillBannedUserDsrResponse, error) {
	actor, err := requireActorFromRequest(ctx, req)
	if err != nil {
		return nil, err
	}
	targetID, err := uuid.ParseUserID(strings.TrimSpace(req.GetTargetUserId().GetValue()))
	if err != nil {
		return nil, ToGRPCError(fmt.Errorf("%w: invalid target_user_id", domain.ErrInvalidArgument))
	}
	reqTypePtr, err := optionalGdprRequestTypeFromProto(req.GetRequestType())
	if err != nil {
		return nil, ToGRPCError(err)
	}
	if reqTypePtr == nil {
		return nil, ToGRPCError(fmt.Errorf("%w: request_type is required", domain.ErrInvalidArgument))
	}
	holdPtr, err := optionalLegalHoldBasisFromProto(req.GetLegalHoldBasis())
	if err != nil {
		return nil, ToGRPCError(err)
	}
	var retExp *time.Time
	if ts := req.GetRetentionExpiresAt(); ts != nil {
		if errInvalidTimestamp(ts) {
			return nil, ToGRPCError(fmt.Errorf("%w: invalid retention_expires_at", domain.ErrInvalidArgument))
		}
		t := ts.AsTime().UTC()
		retExp = &t
	}

	out, err := h.svc.AdminFulfillBannedUserDsr(ctx, service.AdminFulfillBannedUserDsrInput{
		Actor:                 actor,
		TargetUserID:          targetID,
		RequestType:           *reqTypePtr,
		VerificationReference: req.GetVerificationReference(),
		LegalHoldBasis:        holdPtr,
		RetentionExpiresAt:    retExp,
		Rationale:             req.GetRationale(),
	})
	if err != nil {
		return nil, ToGRPCError(err)
	}

	resp := &useradminv1.AdminFulfillBannedUserDsrResponse{
		Request:        gdprRequestToProto(out.Request),
		AccountStatus:  AccountStatusToProto(out.AccountStatus),
		ServiceVersion: out.ServiceVersion,
	}
	if out.ExportArtifact != nil {
		resp.ExportStatus = dataExportStatusToProto(out.Request, out.ExportArtifact, resolveEvaluatedAt(out.EvaluatedAt))
	}
	return resp, nil
}

func resolveEvaluatedAt(ts time.Time) time.Time {
	if ts.IsZero() {
		return time.Now().UTC()
	}
	return ts.UTC()
}

func errInvalidTimestamp(ts *timestamppb.Timestamp) bool {
	return ts == nil || ts.CheckValid() != nil || ts.AsTime().IsZero()
}
