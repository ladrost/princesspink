// SPDX-License-Identifier: BSD-3-Clause

package transport

import (
	"context"
	"fmt"
	"time"

	useradminv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/useradmin/v1"
	"github.com/ladrost/princesspink/services/user-admin/internal/domain"
	"github.com/ladrost/princesspink/services/user-admin/internal/service"
)

// gdprHandler adapts [*service.GdprService] to [useradminv1.GdprServiceServer].
// Second-half GDPR Art. 17 erasure, Art. 18 restriction, Art. 19 acks, Art. 21
// objections, and admin DSR review RPCs remain on the embedded
// [useradminv1.UnimplementedGdprServiceServer] until P1-24.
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
		ExportStatus:   dataExportStatusToProto(out.Request, out.Artifact, time.Now().UTC()),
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
