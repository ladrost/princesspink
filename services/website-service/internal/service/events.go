// SPDX-License-Identifier: BSD-3-Clause

package service

import (
	"context"
	"fmt"
	"time"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"
	"google.golang.org/protobuf/types/known/timestamppb"

	commonv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/common/v1"
	websitev1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/website/v1"
	"github.com/ladrost/princesspink/libs/telemetry"
	"github.com/ladrost/princesspink/libs/uuid"
	"github.com/ladrost/princesspink/services/website-service/internal/domain"
)

const (
	// SubjectPagePublished is the NATS JetStream subject for newly published
	// static page revisions on stream WEBSITE_EVENTS.
	SubjectPagePublished = "website.page.published"

	subjectPageRolledBack          = "website.page.rolled_back"
	subjectServiceResultsRefreshed = "website.service_results.refreshed"

	eventProducerService = "website-service"
	eventSchemaVersion   = "v1"
)

func buildPagePublishedOutboxEvent(
	ctx context.Context,
	serviceVersion string,
	correlationID uuid.CorrelationID,
	page domain.StaticPage,
	rev domain.PageRevision,
	publishedBy uuid.UserID,
	publishedAt time.Time,
) (domain.OutboxEvent, error) {
	payload := &websitev1.WebsitePagePublishedEvent{
		PageId:            toProtoUUID(page.ID),
		Slug:              page.Slug,
		PageType:          toProtoPageType(page.PageType),
		Locale:            page.Locale,
		AccessScope:       toProtoAccessScope(page.AccessScope),
		RevisionId:        toProtoUUID(rev.ID),
		RevisionNumber:    rev.RevisionNumber,
		Etag:              domain.FormatStrongETag(rev.ContentSHA384, rev.RevisionNumber),
		ContentSha384:     rev.ContentSHA384,
		PublishedByUserId: toProtoUUID(publishedBy.UUID()),
		PublishedAt:       timestamppb.New(publishedAt.UTC()),
	}
	return wrapEnvelopeOutboxEvent(ctx, SubjectPagePublished, serviceVersion, correlationID, publishedAt, payload)
}

func buildPageRolledBackOutboxEvent(
	ctx context.Context,
	serviceVersion string,
	correlationID uuid.CorrelationID,
	page domain.StaticPage,
	restored domain.PageRevision,
	previousRevID *uuid.UUID,
	rolledBackBy uuid.UserID,
	rolledBackAt time.Time,
) (domain.OutboxEvent, error) {
	var prevProto *commonv1.Uuid
	if previousRevID != nil {
		prevProto = toProtoUUID(*previousRevID)
	}
	payload := &websitev1.WebsitePageRolledBackEvent{
		PageId:                 toProtoUUID(page.ID),
		Slug:                   page.Slug,
		PageType:               toProtoPageType(page.PageType),
		Locale:                 page.Locale,
		PreviousRevisionId:     prevProto,
		RestoredRevisionId:     toProtoUUID(restored.ID),
		RestoredRevisionNumber: restored.RevisionNumber,
		Etag:                   domain.FormatStrongETag(restored.ContentSHA384, restored.RevisionNumber),
		ContentSha384:          restored.ContentSHA384,
		RolledBackByUserId:     toProtoUUID(rolledBackBy.UUID()),
		RolledBackAt:           timestamppb.New(rolledBackAt.UTC()),
	}
	return wrapEnvelopeOutboxEvent(ctx, subjectPageRolledBack, serviceVersion, correlationID, rolledBackAt, payload)
}

func buildSnapshotRefreshedOutboxEvent(
	ctx context.Context,
	serviceVersion string,
	correlationID uuid.CorrelationID,
	snap domain.PortalWidgetSnapshot,
) (domain.OutboxEvent, error) {
	payload := &websitev1.WebsiteServiceResultsRefreshedEvent{
		SnapshotId:    toProtoUUID(snap.ID),
		WidgetKey:     toProtoPortalWidgetKey(snap.WidgetKey),
		SourceService: snap.SourceService,
		ContentSha384: snap.ContentSHA384,
		RefreshedAt:   timestamppb.New(snap.RefreshedAt.UTC()),
		ExpiresAt:     timestamppb.New(snap.ExpiresAt.UTC()),
	}
	return wrapEnvelopeOutboxEvent(ctx, subjectServiceResultsRefreshed, serviceVersion, correlationID, snap.RefreshedAt, payload)
}

func wrapEnvelopeOutboxEvent(
	ctx context.Context,
	subject string,
	serviceVersion string,
	correlationID uuid.CorrelationID,
	occurredAt time.Time,
	payloadMsg proto.Message,
) (domain.OutboxEvent, error) {
	eventID, err := uuid.NewV7()
	if err != nil {
		return domain.OutboxEvent{}, fmt.Errorf("generate event uuidv7: %w", err)
	}
	if correlationID.IsNil() {
		corrID, corrErr := uuid.NewCorrelationID()
		if corrErr != nil {
			return domain.OutboxEvent{}, fmt.Errorf("generate correlation uuidv7: %w", corrErr)
		}
		correlationID = corrID
	}

	anyPayload, err := anypb.New(payloadMsg)
	if err != nil {
		return domain.OutboxEvent{}, fmt.Errorf("pack event payload into Any: %w", err)
	}

	rawHeaders := telemetry.InjectNATSHeaders(ctx, nil)
	headers := make(map[string]string, len(rawHeaders)+2)
	for k, vals := range rawHeaders {
		if len(vals) > 0 && vals[0] != "" {
			headers[k] = vals[0]
		}
	}
	headers["x-correlation-id"] = correlationID.String()
	headers["x-service-version"] = serviceVersion

	env := &commonv1.EventEnvelope{
		EventId:         toProtoUUID(eventID),
		Subject:         subject,
		OccurredAt:      timestamppb.New(occurredAt.UTC()),
		CorrelationId:   toProtoUUID(correlationID.UUID()),
		ProducerService: eventProducerService,
		ServiceVersion:  serviceVersion,
		SchemaVersion:   eventSchemaVersion,
		Traceparent:     headers["traceparent"],
		Tracestate:      headers["tracestate"],
		Payload:         anyPayload,
	}

	bytes, err := proto.Marshal(env)
	if err != nil {
		return domain.OutboxEvent{}, fmt.Errorf("marshal EventEnvelope for %s: %w", subject, err)
	}

	return domain.OutboxEvent{
		ID:        eventID,
		Subject:   subject,
		Payload:   bytes,
		Headers:   headers,
		CreatedAt: occurredAt.UTC(),
	}, nil
}

func toProtoUUID(id uuid.UUID) *commonv1.Uuid {
	if id.IsNil() {
		return nil
	}
	return &commonv1.Uuid{Value: id.String()}
}

func toProtoPageType(t domain.PageType) websitev1.PageType {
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

func toProtoAccessScope(s domain.PageAccessScope) websitev1.PageAccessScope {
	switch s {
	case domain.PageAccessScopePublic:
		return websitev1.PageAccessScope_PAGE_ACCESS_SCOPE_PUBLIC
	case domain.PageAccessScopeAuthenticatedRBAC:
		return websitev1.PageAccessScope_PAGE_ACCESS_SCOPE_AUTHENTICATED_RBAC
	default:
		return websitev1.PageAccessScope_PAGE_ACCESS_SCOPE_UNSPECIFIED
	}
}

func toProtoPortalWidgetKey(k domain.PortalWidgetKey) websitev1.PortalWidgetKey {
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
