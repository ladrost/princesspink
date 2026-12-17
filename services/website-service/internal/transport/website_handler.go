// SPDX-License-Identifier: BSD-3-Clause

package transport

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	commonv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/common/v1"
	websitev1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/website/v1"
	"github.com/ladrost/princesspink/libs/uuid"
	"github.com/ladrost/princesspink/services/website-service/internal/domain"
	"github.com/ladrost/princesspink/services/website-service/internal/service"
)

const (
	defaultPageSize = 25
	maxPageSize     = 100
)

// WebsiteHandler adapts [service.WebsiteService] to the
// princesspink.website.v1.WebsiteService gRPC contract.
type WebsiteHandler struct {
	websitev1.UnimplementedWebsiteServiceServer
	svc *service.WebsiteService
}

// NewWebsiteHandler constructs a [WebsiteHandler].
func NewWebsiteHandler(svc *service.WebsiteService) (*WebsiteHandler, error) {
	if svc == nil {
		return nil, fmt.Errorf("%w: WebsiteService is nil", domain.ErrInvalidArgument)
	}
	return &WebsiteHandler{svc: svc}, nil
}

// GetPublicSystemPage retrieves one of the three strictly public system pages
// (LANDING_PAGE, IMPRINT, PRIVACY_POLICY) with ETag conditional support.
func (h *WebsiteHandler) GetPublicSystemPage(
	ctx context.Context,
	req *websitev1.GetPublicSystemPageRequest,
) (*websitev1.GetPublicSystemPageResponse, error) {
	if req == nil {
		return nil, status.Error(codes.InvalidArgument, "request must not be nil")
	}
	pageType, err := publicSystemPageTypeFromProto(req.GetPageType())
	if err != nil {
		return nil, toGRPCError(err)
	}
	res, err := h.svc.GetPublicSystemPage(ctx, pageType, req.GetLocale(), req.GetIfNoneMatchEtag())
	if err != nil {
		return nil, toGRPCError(err)
	}
	resp := &websitev1.GetPublicSystemPageResponse{
		NotModified:    res.NotModified,
		ServiceVersion: h.svc.ServiceVersion(),
	}
	if !res.NotModified {
		viewPB, convErr := pageViewToProto(res.View)
		if convErr != nil {
			return nil, toGRPCError(convErr)
		}
		resp.PageView = viewPB
	}
	return resp, nil
}

// GetCustomPage retrieves an authenticated RBAC-gated CUSTOM_STATIC page.
func (h *WebsiteHandler) GetCustomPage(
	ctx context.Context,
	req *websitev1.GetCustomPageRequest,
) (*websitev1.GetCustomPageResponse, error) {
	if req == nil {
		return nil, status.Error(codes.InvalidArgument, "request must not be nil")
	}
	actor, err := actorFromProto(req.GetActor())
	if err != nil {
		return nil, toGRPCError(err)
	}
	res, err := h.svc.GetCustomPage(ctx, actor, req.GetSlug(), req.GetLocale(), req.GetIfNoneMatchEtag())
	if err != nil {
		return nil, toGRPCError(err)
	}
	resp := &websitev1.GetCustomPageResponse{
		NotModified:    res.NotModified,
		ServiceVersion: h.svc.ServiceVersion(),
	}
	if !res.NotModified {
		viewPB, convErr := pageViewToProto(res.View)
		if convErr != nil {
			return nil, toGRPCError(convErr)
		}
		resp.PageView = viewPB
	}
	return resp, nil
}

// ListPages lists static pages for MFA-verified SYSTEM_ADMIN administration.
func (h *WebsiteHandler) ListPages(
	ctx context.Context,
	req *websitev1.ListPagesRequest,
) (*websitev1.ListPagesResponse, error) {
	if req == nil {
		return nil, status.Error(codes.InvalidArgument, "request must not be nil")
	}
	actor, err := actorFromProto(req.GetActor())
	if err != nil {
		return nil, toGRPCError(err)
	}
	scopeFilter, err := accessScopeFilterFromProto(req.GetAccessScopeFilter())
	if err != nil {
		return nil, toGRPCError(err)
	}
	pages, err := h.svc.ListPages(ctx, actor, scopeFilter, req.GetLocaleFilter())
	if err != nil {
		return nil, toGRPCError(err)
	}

	slice, pageInfo, err := paginateSlice(pages, req.GetPage())
	if err != nil {
		return nil, toGRPCError(err)
	}
	pbPages := make([]*websitev1.StaticPage, 0, len(slice))
	for _, p := range slice {
		pbPages = append(pbPages, staticPageToProto(p))
	}
	return &websitev1.ListPagesResponse{
		Pages:          pbPages,
		PageInfo:       pageInfo,
		ServiceVersion: h.svc.ServiceVersion(),
	}, nil
}

// ListPageRevisions lists revisions for a single page newest first.
func (h *WebsiteHandler) ListPageRevisions(
	ctx context.Context,
	req *websitev1.ListPageRevisionsRequest,
) (*websitev1.ListPageRevisionsResponse, error) {
	if req == nil {
		return nil, status.Error(codes.InvalidArgument, "request must not be nil")
	}
	actor, pageID, err := parseActorAndPageID(req.GetActor(), req.GetPageId())
	if err != nil {
		return nil, err
	}
	revs, err := h.svc.ListPageRevisions(ctx, actor, pageID)
	if err != nil {
		return nil, toGRPCError(err)
	}

	slice, pageInfo, err := paginateSlice(revs, req.GetPage())
	if err != nil {
		return nil, toGRPCError(err)
	}
	pbRevs := make([]*websitev1.PageRevision, 0, len(slice))
	for _, rev := range slice {
		revPB, convErr := pageRevisionToProto(rev)
		if convErr != nil {
			return nil, toGRPCError(convErr)
		}
		pbRevs = append(pbRevs, revPB)
	}
	return &websitev1.ListPageRevisionsResponse{
		Revisions:      pbRevs,
		PageInfo:       pageInfo,
		ServiceVersion: h.svc.ServiceVersion(),
	}, nil
}

// GetPageRevision returns a single page revision and its owning StaticPage.
func (h *WebsiteHandler) GetPageRevision(
	ctx context.Context,
	req *websitev1.GetPageRevisionRequest,
) (*websitev1.GetPageRevisionResponse, error) {
	if req == nil {
		return nil, status.Error(codes.InvalidArgument, "request must not be nil")
	}
	actor, pageID, revID, err := parseActorPageAndRevisionIDs(req.GetActor(), req.GetPageId(), req.GetRevisionId(), "revision_id")
	if err != nil {
		return nil, err
	}

	page, rev, err := h.svc.GetPageRevision(ctx, actor, pageID, revID)
	if err != nil {
		return nil, toGRPCError(err)
	}
	revPB, err := pageRevisionToProto(rev)
	if err != nil {
		return nil, toGRPCError(err)
	}
	return &websitev1.GetPageRevisionResponse{
		Page:           staticPageToProto(page),
		Revision:       revPB,
		ServiceVersion: h.svc.ServiceVersion(),
	}, nil
}

// CreateCustomPage creates a new CUSTOM_STATIC page and its initial DRAFT revision.
func (h *WebsiteHandler) CreateCustomPage(
	ctx context.Context,
	req *websitev1.CreateCustomPageRequest,
) (*websitev1.CreateCustomPageResponse, error) {
	if req == nil {
		return nil, status.Error(codes.InvalidArgument, "request must not be nil")
	}
	actor, err := actorFromProto(req.GetActor())
	if err != nil {
		return nil, toGRPCError(err)
	}
	roles, err := rolesFromProto(req.GetAllowedRoles())
	if err != nil {
		return nil, toGRPCError(err)
	}
	page, rev, err := h.svc.CreateCustomPage(
		ctx,
		actor,
		req.GetSlug(),
		req.GetLocale(),
		req.GetTitle(),
		req.GetMetaDescription(),
		req.GetContentMarkdown(),
		structToMap(req.GetShowcaseConfig()),
		roles,
		req.GetChangeSummary(),
	)
	if err != nil {
		return nil, toGRPCError(err)
	}
	revPB, err := pageRevisionToProto(rev)
	if err != nil {
		return nil, toGRPCError(err)
	}
	return &websitev1.CreateCustomPageResponse{
		Page:           staticPageToProto(page),
		DraftRevision:  revPB,
		ServiceVersion: h.svc.ServiceVersion(),
	}, nil
}

// SavePageDraft creates or updates an unpublished DRAFT revision.
func (h *WebsiteHandler) SavePageDraft(
	ctx context.Context,
	req *websitev1.SavePageDraftRequest,
) (*websitev1.SavePageDraftResponse, error) {
	if req == nil {
		return nil, status.Error(codes.InvalidArgument, "request must not be nil")
	}
	actor, pageID, err := parseActorAndPageID(req.GetActor(), req.GetPageId())
	if err != nil {
		return nil, err
	}
	var draftRevID *uuid.UUID
	if req.GetDraftRevisionId() != nil {
		parsedRev, revErr := uuid.ParseNonNil(req.GetDraftRevisionId().GetValue())
		if revErr != nil {
			return nil, toGRPCError(fmt.Errorf("%w: invalid draft_revision_id: %w", domain.ErrInvalidArgument, revErr))
		}
		draftRevID = &parsedRev
	}
	roles, err := rolesFromProto(req.GetAllowedRoles())
	if err != nil {
		return nil, toGRPCError(err)
	}

	page, rev, err := h.svc.SavePageDraft(
		ctx,
		actor,
		pageID,
		req.GetExpectedVersion(),
		draftRevID,
		req.GetTitle(),
		req.GetMetaDescription(),
		req.GetContentMarkdown(),
		structToMap(req.GetShowcaseConfig()),
		roles,
		req.GetChangeSummary(),
	)
	if err != nil {
		return nil, toGRPCError(err)
	}
	revPB, err := pageRevisionToProto(rev)
	if err != nil {
		return nil, toGRPCError(err)
	}
	return &websitev1.SavePageDraftResponse{
		Page:           staticPageToProto(page),
		DraftRevision:  revPB,
		ServiceVersion: h.svc.ServiceVersion(),
	}, nil
}

// PreviewPageDraft compiles and sanitizes candidate Markdown without persisting state.
func (h *WebsiteHandler) PreviewPageDraft(
	ctx context.Context,
	req *websitev1.PreviewPageDraftRequest,
) (*websitev1.PreviewPageDraftResponse, error) {
	if req == nil {
		return nil, status.Error(codes.InvalidArgument, "request must not be nil")
	}
	actor, err := actorFromProto(req.GetActor())
	if err != nil {
		return nil, toGRPCError(err)
	}
	pageType, err := pageTypeFromProto(req.GetPageType())
	if err != nil {
		return nil, toGRPCError(err)
	}

	res, err := h.svc.PreviewPageDraft(
		ctx,
		actor,
		pageType,
		req.GetTitle(),
		req.GetMetaDescription(),
		req.GetContentMarkdown(),
		structToMap(req.GetShowcaseConfig()),
	)
	if err != nil {
		return nil, toGRPCError(err)
	}
	return &websitev1.PreviewPageDraftResponse{
		RenderedHtml:   res.RenderedHTML,
		ContentSha384:  res.ContentSHA384,
		PolicyWarnings: res.PolicyWarnings,
		ServiceVersion: h.svc.ServiceVersion(),
	}, nil
}

// PublishPageRevision seals a DRAFT revision as PUBLISHED and updates publication.
func (h *WebsiteHandler) PublishPageRevision(
	ctx context.Context,
	req *websitev1.PublishPageRevisionRequest,
) (*websitev1.PublishPageRevisionResponse, error) {
	if req == nil {
		return nil, status.Error(codes.InvalidArgument, "request must not be nil")
	}
	actor, pageID, revID, err := parseActorPageAndRevisionIDs(req.GetActor(), req.GetPageId(), req.GetRevisionId(), "revision_id")
	if err != nil {
		return nil, err
	}

	view, err := h.svc.PublishPageRevision(ctx, actor, pageID, revID, req.GetExpectedVersion())
	if err != nil {
		return nil, toGRPCError(err)
	}
	viewPB, err := pageViewToProto(view)
	if err != nil {
		return nil, toGRPCError(err)
	}
	return &websitev1.PublishPageRevisionResponse{
		PageView:       viewPB,
		ServiceVersion: h.svc.ServiceVersion(),
	}, nil
}

// RollbackPage switches publication back to an earlier immutable PUBLISHED revision.
func (h *WebsiteHandler) RollbackPage(
	ctx context.Context,
	req *websitev1.RollbackPageRequest,
) (*websitev1.RollbackPageResponse, error) {
	if req == nil {
		return nil, status.Error(codes.InvalidArgument, "request must not be nil")
	}
	actor, pageID, targetRevID, err := parseActorPageAndRevisionIDs(req.GetActor(), req.GetPageId(), req.GetTargetRevisionId(), "target_revision_id")
	if err != nil {
		return nil, err
	}

	view, err := h.svc.RollbackPage(ctx, actor, pageID, targetRevID, req.GetExpectedVersion(), req.GetRationale())
	if err != nil {
		return nil, toGRPCError(err)
	}
	viewPB, err := pageViewToProto(view)
	if err != nil {
		return nil, toGRPCError(err)
	}
	return &websitev1.RollbackPageResponse{
		PageView:       viewPB,
		ServiceVersion: h.svc.ServiceVersion(),
	}, nil
}

// UnpublishCustomPage unpublishes an authenticated CUSTOM_STATIC page only.
func (h *WebsiteHandler) UnpublishCustomPage(
	ctx context.Context,
	req *websitev1.UnpublishCustomPageRequest,
) (*websitev1.UnpublishCustomPageResponse, error) {
	if req == nil {
		return nil, status.Error(codes.InvalidArgument, "request must not be nil")
	}
	actor, pageID, err := parseActorAndPageID(req.GetActor(), req.GetPageId())
	if err != nil {
		return nil, err
	}

	page, err := h.svc.UnpublishCustomPage(ctx, actor, pageID, req.GetExpectedVersion(), req.GetRationale())
	if err != nil {
		return nil, toGRPCError(err)
	}
	return &websitev1.UnpublishCustomPageResponse{
		Page:           staticPageToProto(page),
		ServiceVersion: h.svc.ServiceVersion(),
	}, nil
}

// GetPortalSnapshot reads an RBAC-gated buffered /portal/* widget snapshot.
func (h *WebsiteHandler) GetPortalSnapshot(
	ctx context.Context,
	req *websitev1.GetPortalSnapshotRequest,
) (*websitev1.GetPortalSnapshotResponse, error) {
	if req == nil {
		return nil, status.Error(codes.InvalidArgument, "request must not be nil")
	}
	actor, err := actorFromProto(req.GetActor())
	if err != nil {
		return nil, toGRPCError(err)
	}
	key, err := widgetKeyFromProto(req.GetWidgetKey())
	if err != nil {
		return nil, toGRPCError(err)
	}

	snap, err := h.svc.GetPortalSnapshot(ctx, actor, key)
	if err != nil {
		return nil, toGRPCError(err)
	}
	resp := &websitev1.GetPortalSnapshotResponse{
		ServiceVersion: h.svc.ServiceVersion(),
	}
	if snap != nil {
		resp.Snapshot = snapshotToProto(*snap)
	}
	return resp, nil
}

// UpsertPortalSnapshot stores a refreshed non-PII /portal/* snapshot.
func (h *WebsiteHandler) UpsertPortalSnapshot(
	ctx context.Context,
	req *websitev1.UpsertPortalSnapshotRequest,
) (*websitev1.UpsertPortalSnapshotResponse, error) {
	if req == nil {
		return nil, status.Error(codes.InvalidArgument, "request must not be nil")
	}
	key, err := widgetKeyFromProto(req.GetWidgetKey())
	if err != nil {
		return nil, toGRPCError(err)
	}
	roles, err := rolesFromProto(req.GetRequiredRoles())
	if err != nil {
		return nil, toGRPCError(err)
	}

	var corrID uuid.CorrelationID
	if req.GetCorrelationId() != nil && req.GetCorrelationId().GetValue() != "" {
		parsed, corrErr := uuid.ParseCorrelationID(req.GetCorrelationId().GetValue())
		if corrErr != nil {
			return nil, toGRPCError(fmt.Errorf("%w: invalid correlation_id: %w", domain.ErrInvalidArgument, corrErr))
		}
		corrID = parsed
	}

	snap, err := h.svc.UpsertPortalSnapshot(ctx, service.UpsertSnapshotInput{
		WidgetKey:            key,
		SourceService:        req.GetSourceService(),
		SourceServiceVersion: req.GetSourceServiceVersion(),
		PayloadJSON:          req.GetPayloadJson(),
		RequiredRoles:        roles,
		TTLSeconds:           req.GetTtlSeconds(),
		CorrelationID:        corrID,
	})
	if err != nil {
		return nil, toGRPCError(err)
	}
	return &websitev1.UpsertPortalSnapshotResponse{
		Snapshot:       snapshotToProto(snap),
		ServiceVersion: h.svc.ServiceVersion(),
	}, nil
}

// CollectUserDataExport implements UserDataExportCollector for GDPR Art. 15/20.
func (h *WebsiteHandler) CollectUserDataExport(
	ctx context.Context,
	req *websitev1.CollectUserDataExportRequest,
) (*websitev1.CollectUserDataExportResponse, error) {
	if req == nil {
		return nil, status.Error(codes.InvalidArgument, "request must not be nil")
	}
	userID, err := uuid.ParseUserID(req.GetUserId().GetValue())
	if err != nil {
		return nil, toGRPCError(fmt.Errorf("%w: invalid user_id: %w", domain.ErrInvalidArgument, err))
	}

	res, err := h.svc.CollectUserDataExport(ctx, userID)
	if err != nil {
		return nil, toGRPCError(err)
	}
	return &websitev1.CollectUserDataExportResponse{
		ContextName:    "website-service",
		PayloadJson:    res.PayloadJSON,
		HasData:        res.HasData,
		ServiceVersion: h.svc.ServiceVersion(),
	}, nil
}

func parseActorAndPageID(ctxActor *commonv1.ActorContext, pageIDProto *commonv1.Uuid) (domain.Actor, uuid.UUID, error) {
	actor, err := actorFromProto(ctxActor)
	if err != nil {
		return domain.Actor{}, uuid.Nil, toGRPCError(err)
	}
	pageID, err := uuid.ParseNonNil(pageIDProto.GetValue())
	if err != nil {
		return domain.Actor{}, uuid.Nil, toGRPCError(fmt.Errorf("%w: invalid page_id: %w", domain.ErrInvalidArgument, err))
	}
	return actor, pageID, nil
}

func parseActorPageAndRevisionIDs(
	ctxActor *commonv1.ActorContext,
	pageIDProto *commonv1.Uuid,
	revIDProto *commonv1.Uuid,
	revField string,
) (domain.Actor, uuid.UUID, uuid.UUID, error) {
	actor, pageID, err := parseActorAndPageID(ctxActor, pageIDProto)
	if err != nil {
		return domain.Actor{}, uuid.Nil, uuid.Nil, err
	}
	revID, err := uuid.ParseNonNil(revIDProto.GetValue())
	if err != nil {
		return domain.Actor{}, uuid.Nil, uuid.Nil, toGRPCError(fmt.Errorf("%w: invalid %s: %w", domain.ErrInvalidArgument, revField, err))
	}
	return actor, pageID, revID, nil
}

func paginateSlice[T any](items []T, pageReq *commonv1.PageRequest) ([]T, *commonv1.PageInfo, error) {
	limit := defaultPageSize
	offset := 0
	if pageReq != nil {
		if pageReq.GetPageSize() > 0 {
			limit = int(pageReq.GetPageSize())
		}
		if limit > maxPageSize {
			limit = maxPageSize
		}
		if rawCur := strings.TrimSpace(pageReq.GetCursor()); rawCur != "" {
			parsed, err := strconv.Atoi(rawCur)
			if err != nil || parsed < 0 {
				return nil, nil, fmt.Errorf("%w: invalid pagination cursor", domain.ErrInvalidArgument)
			}
			offset = parsed
		}
	}

	if offset >= len(items) {
		return nil, &commonv1.PageInfo{HasMore: false}, nil
	}
	end := offset + limit
	hasMore := false
	nextCursor := ""
	if end < len(items) {
		hasMore = true
		nextCursor = strconv.Itoa(end)
	} else {
		end = len(items)
	}
	return items[offset:end], &commonv1.PageInfo{
		NextCursor: nextCursor,
		HasMore:    hasMore,
	}, nil
}
