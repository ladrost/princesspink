// SPDX-License-Identifier: BSD-3-Clause

package transport

import (
	"fmt"
	"time"

	"google.golang.org/protobuf/types/known/structpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	commonv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/common/v1"
	websitev1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/website/v1"
	"github.com/ladrost/princesspink/libs/uuid"
	"github.com/ladrost/princesspink/services/website-service/internal/domain"
)

func actorFromProto(ctxActor *commonv1.ActorContext) (domain.Actor, error) {
	if ctxActor == nil || ctxActor.GetUserId() == nil {
		return domain.Actor{}, fmt.Errorf("%w: actor context with user_id is required", domain.ErrUnauthenticated)
	}
	uid, err := uuid.ParseUserID(ctxActor.GetUserId().GetValue())
	if err != nil {
		return domain.Actor{}, fmt.Errorf("%w: invalid actor.user_id: %w", domain.ErrUnauthenticated, err)
	}

	var sessionID uuid.UUID
	if ctxActor.GetSessionId() != nil && ctxActor.GetSessionId().GetValue() != "" {
		parsedSess, sessErr := uuid.ParseNonNil(ctxActor.GetSessionId().GetValue())
		if sessErr != nil {
			return domain.Actor{}, fmt.Errorf("%w: invalid actor.session_id: %w", domain.ErrUnauthenticated, sessErr)
		}
		sessionID = parsedSess
	}

	var role domain.Role
	if ctxActor.GetRole() != commonv1.Role_ROLE_UNSPECIFIED {
		parsedRole, roleErr := roleFromProto(ctxActor.GetRole())
		if roleErr != nil {
			return domain.Actor{}, roleErr
		}
		role = parsedRole
	}

	var corrID uuid.CorrelationID
	if ctxActor.GetCorrelationId() != nil && ctxActor.GetCorrelationId().GetValue() != "" {
		parsedCorr, corrErr := uuid.ParseCorrelationID(ctxActor.GetCorrelationId().GetValue())
		if corrErr == nil {
			corrID = parsedCorr
		}
	}

	var mfaAt *time.Time
	if ctxActor.GetMfaVerifiedAt() != nil {
		t := ctxActor.GetMfaVerifiedAt().AsTime().UTC()
		mfaAt = &t
	}

	return domain.Actor{
		UserID:                  uid,
		Role:                    role,
		SessionID:               sessionID,
		MFAVerified:             ctxActor.GetMfaVerified(),
		MFAVerifiedAt:           mfaAt,
		BootstrapOnboardingOnly: ctxActor.GetBootstrapOnboardingOnly(),
		CorrelationID:           corrID,
	}, nil
}

func roleFromProto(r commonv1.Role) (domain.Role, error) {
	switch r {
	case commonv1.Role_ROLE_PLAYER:
		return domain.RolePlayer, nil
	case commonv1.Role_ROLE_GAME_MASTER:
		return domain.RoleGameMaster, nil
	case commonv1.Role_ROLE_SYSTEM_ADMIN:
		return domain.RoleSystemAdmin, nil
	case commonv1.Role_ROLE_SCIENTIST:
		return domain.RoleScientist, nil
	default:
		return "", fmt.Errorf("%w: invalid role %s", domain.ErrInvalidArgument, r.String())
	}
}

func roleToProto(r domain.Role) commonv1.Role {
	switch r {
	case domain.RolePlayer:
		return commonv1.Role_ROLE_PLAYER
	case domain.RoleGameMaster:
		return commonv1.Role_ROLE_GAME_MASTER
	case domain.RoleSystemAdmin:
		return commonv1.Role_ROLE_SYSTEM_ADMIN
	case domain.RoleScientist:
		return commonv1.Role_ROLE_SCIENTIST
	default:
		return commonv1.Role_ROLE_UNSPECIFIED
	}
}

func rolesFromProto(roles []commonv1.Role) ([]domain.Role, error) {
	out := make([]domain.Role, 0, len(roles))
	for _, r := range roles {
		parsed, err := roleFromProto(r)
		if err != nil {
			return nil, err
		}
		out = append(out, parsed)
	}
	return out, nil
}

func publicSystemPageTypeFromProto(t websitev1.PublicSystemPageType) (domain.PublicSystemPageType, error) {
	switch t {
	case websitev1.PublicSystemPageType_PUBLIC_SYSTEM_PAGE_TYPE_LANDING_PAGE:
		return domain.PublicSystemPageLandingPage, nil
	case websitev1.PublicSystemPageType_PUBLIC_SYSTEM_PAGE_TYPE_IMPRINT:
		return domain.PublicSystemPageImprint, nil
	case websitev1.PublicSystemPageType_PUBLIC_SYSTEM_PAGE_TYPE_PRIVACY_POLICY:
		return domain.PublicSystemPagePrivacyPolicy, nil
	default:
		return "", fmt.Errorf("%w: invalid public_system_page_type %s", domain.ErrInvalidArgument, t.String())
	}
}

func pageTypeFromProto(t websitev1.PageType) (domain.PageType, error) {
	switch t {
	case websitev1.PageType_PAGE_TYPE_LANDING_PAGE:
		return domain.PageTypeLandingPage, nil
	case websitev1.PageType_PAGE_TYPE_IMPRINT:
		return domain.PageTypeImprint, nil
	case websitev1.PageType_PAGE_TYPE_PRIVACY_POLICY:
		return domain.PageTypePrivacyPolicy, nil
	case websitev1.PageType_PAGE_TYPE_CUSTOM_STATIC:
		return domain.PageTypeCustomStatic, nil
	default:
		return "", fmt.Errorf("%w: invalid page_type %s", domain.ErrInvalidArgument, t.String())
	}
}

func pageTypeToProto(t domain.PageType) websitev1.PageType {
	switch t {
	case domain.PageTypeLandingPage:
		return websitev1.PageType_PAGE_TYPE_LANDING_PAGE
	case domain.PageTypeImprint:
		return websitev1.PageType_PAGE_TYPE_IMPRINT
	case domain.PageTypePrivacyPolicy:
		return websitev1.PageType_PAGE_TYPE_PRIVACY_POLICY
	case domain.PageTypeCustomStatic:
		return websitev1.PageType_PAGE_TYPE_CUSTOM_STATIC
	default:
		return websitev1.PageType_PAGE_TYPE_UNSPECIFIED
	}
}

func accessScopeToProto(s domain.PageAccessScope) websitev1.PageAccessScope {
	switch s {
	case domain.PageAccessScopePublic:
		return websitev1.PageAccessScope_PAGE_ACCESS_SCOPE_PUBLIC
	case domain.PageAccessScopeAuthenticatedRBAC:
		return websitev1.PageAccessScope_PAGE_ACCESS_SCOPE_AUTHENTICATED_RBAC
	default:
		return websitev1.PageAccessScope_PAGE_ACCESS_SCOPE_UNSPECIFIED
	}
}

func accessScopeFilterFromProto(s websitev1.PageAccessScope) (*domain.PageAccessScope, error) {
	switch s {
	case websitev1.PageAccessScope_PAGE_ACCESS_SCOPE_UNSPECIFIED:
		return nil, nil
	case websitev1.PageAccessScope_PAGE_ACCESS_SCOPE_PUBLIC:
		val := domain.PageAccessScopePublic
		return &val, nil
	case websitev1.PageAccessScope_PAGE_ACCESS_SCOPE_AUTHENTICATED_RBAC:
		val := domain.PageAccessScopeAuthenticatedRBAC
		return &val, nil
	default:
		return nil, fmt.Errorf("%w: invalid page_access_scope %s", domain.ErrInvalidArgument, s.String())
	}
}

func revisionStatusToProto(s domain.PageRevisionStatus) websitev1.PageRevisionStatus {
	switch s {
	case domain.PageRevisionStatusDraft:
		return websitev1.PageRevisionStatus_PAGE_REVISION_STATUS_DRAFT
	case domain.PageRevisionStatusPublished:
		return websitev1.PageRevisionStatus_PAGE_REVISION_STATUS_PUBLISHED
	default:
		return websitev1.PageRevisionStatus_PAGE_REVISION_STATUS_UNSPECIFIED
	}
}

func widgetKeyFromProto(k websitev1.PortalWidgetKey) (domain.PortalWidgetKey, error) {
	switch k {
	case websitev1.PortalWidgetKey_PORTAL_WIDGET_KEY_WORLD_CHAT_DIRECTORY:
		return domain.PortalWidgetWorldChatDirectory, nil
	case websitev1.PortalWidgetKey_PORTAL_WIDGET_KEY_POPULATION_STATS:
		return domain.PortalWidgetPopulationStats, nil
	case websitev1.PortalWidgetKey_PORTAL_WIDGET_KEY_COMMUNITY_ALMANACS:
		return domain.PortalWidgetCommunityAlmanacs, nil
	case websitev1.PortalWidgetKey_PORTAL_WIDGET_KEY_CODEX_STATS:
		return domain.PortalWidgetCodexStats, nil
	case websitev1.PortalWidgetKey_PORTAL_WIDGET_KEY_PLATFORM_STATUS:
		return domain.PortalWidgetPlatformStatus, nil
	default:
		return "", fmt.Errorf("%w: invalid portal widget_key %s", domain.ErrInvalidArgument, k.String())
	}
}

func widgetKeyToProto(k domain.PortalWidgetKey) websitev1.PortalWidgetKey {
	switch k {
	case domain.PortalWidgetWorldChatDirectory:
		return websitev1.PortalWidgetKey_PORTAL_WIDGET_KEY_WORLD_CHAT_DIRECTORY
	case domain.PortalWidgetPopulationStats:
		return websitev1.PortalWidgetKey_PORTAL_WIDGET_KEY_POPULATION_STATS
	case domain.PortalWidgetCommunityAlmanacs:
		return websitev1.PortalWidgetKey_PORTAL_WIDGET_KEY_COMMUNITY_ALMANACS
	case domain.PortalWidgetCodexStats:
		return websitev1.PortalWidgetKey_PORTAL_WIDGET_KEY_CODEX_STATS
	case domain.PortalWidgetPlatformStatus:
		return websitev1.PortalWidgetKey_PORTAL_WIDGET_KEY_PLATFORM_STATUS
	default:
		return websitev1.PortalWidgetKey_PORTAL_WIDGET_KEY_UNSPECIFIED
	}
}

func staticPageToProto(p domain.StaticPage) *websitev1.StaticPage {
	roles := make([]commonv1.Role, 0, len(p.AllowedRoles))
	for _, r := range p.AllowedRoles {
		roles = append(roles, roleToProto(r))
	}
	var pubRev *commonv1.Uuid
	if p.PublishedRevisionID != nil && !p.PublishedRevisionID.IsNil() {
		pubRev = uuidToProto(*p.PublishedRevisionID)
	}
	return &websitev1.StaticPage{
		PageId:              uuidToProto(p.ID),
		Slug:                p.Slug,
		PageType:            pageTypeToProto(p.PageType),
		Locale:              p.Locale,
		IsSystemPage:        p.IsSystemPage,
		AccessScope:         accessScopeToProto(p.AccessScope),
		Version:             p.Version,
		AllowedRoles:        roles,
		PublishedRevisionId: pubRev,
		CreatedAt:           timestamppb.New(p.CreatedAt.UTC()),
		UpdatedAt:           timestamppb.New(p.UpdatedAt.UTC()),
	}
}

func pageRevisionToProto(rev domain.PageRevision) (*websitev1.PageRevision, error) {
	var showcasePB *structpb.Struct
	if len(rev.ShowcaseConfig) > 0 {
		var err error
		showcasePB, err = structpb.NewStruct(rev.ShowcaseConfig)
		if err != nil {
			return nil, fmt.Errorf("encode showcase_config struct: %w", err)
		}
	}
	return &websitev1.PageRevision{
		RevisionId:             uuidToProto(rev.ID),
		PageId:                 uuidToProto(rev.PageID),
		RevisionNumber:         rev.RevisionNumber,
		Title:                  rev.Title,
		MetaDescription:        rev.MetaDescription,
		ContentMarkdown:        rev.ContentMarkdown,
		RenderedHtml:           rev.RenderedHTML,
		ContentSha384:          rev.ContentSHA384,
		ShowcaseConfig:         showcasePB,
		Status:                 revisionStatusToProto(rev.Status),
		RequiresOperatorReview: rev.RequiresOperatorReview,
		ChangeSummary:          rev.ChangeSummary,
		AuthorUserId:           uuidToProto(rev.AuthorUserID.UUID()),
		ServiceVersion:         rev.ServiceVersion,
		CreatedAt:              timestamppb.New(rev.CreatedAt.UTC()),
	}, nil
}

func pageViewToProto(v domain.PageView) (*websitev1.PageView, error) {
	revPB, err := pageRevisionToProto(v.Revision)
	if err != nil {
		return nil, err
	}
	return &websitev1.PageView{
		Page:              staticPageToProto(v.Page),
		Revision:          revPB,
		Etag:              v.ETag,
		ContentSha384:     v.ContentSHA384,
		PublishedAt:       timestamppb.New(v.PublishedAt.UTC()),
		PublishedByUserId: uuidToProto(v.PublishedByUserID.UUID()),
	}, nil
}

func snapshotToProto(s domain.PortalWidgetSnapshot) *websitev1.PortalWidgetSnapshot {
	roles := make([]commonv1.Role, 0, len(s.RequiredRoles))
	for _, r := range s.RequiredRoles {
		roles = append(roles, roleToProto(r))
	}
	return &websitev1.PortalWidgetSnapshot{
		SnapshotId:     uuidToProto(s.ID),
		WidgetKey:      widgetKeyToProto(s.WidgetKey),
		SourceService:  s.SourceService,
		PayloadJson:    append([]byte(nil), s.PayloadJSON...),
		ContentSha384:  s.ContentSHA384,
		RequiredRoles:  roles,
		RefreshedAt:    timestamppb.New(s.RefreshedAt.UTC()),
		ExpiresAt:      timestamppb.New(s.ExpiresAt.UTC()),
		IsStale:        s.IsStale,
		ServiceVersion: s.ServiceVersion,
	}
}

func structToMap(s *structpb.Struct) map[string]any {
	if s == nil {
		return nil
	}
	return s.AsMap()
}

func uuidToProto(id uuid.UUID) *commonv1.Uuid {
	if id.IsNil() {
		return nil
	}
	return &commonv1.Uuid{Value: id.String()}
}
