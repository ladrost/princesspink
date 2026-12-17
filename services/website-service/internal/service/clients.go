// SPDX-License-Identifier: BSD-3-Clause

package service

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"

	sharedcfg "github.com/ladrost/princesspink/libs/config"
	chatv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/chat/v1"
	commonv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/common/v1"
	useradminv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/useradmin/v1"
	"github.com/ladrost/princesspink/libs/proto/grpcutil"
	"github.com/ladrost/princesspink/libs/telemetry"
	"github.com/ladrost/princesspink/libs/uuid"
	svccfg "github.com/ladrost/princesspink/services/website-service/internal/config"
	"github.com/ladrost/princesspink/services/website-service/internal/domain"
)

// BuildClientTLSConfig derives outbound gRPC [grpcutil.TLSConfig] from explicit
// client overrides falling back to server mTLS paths and ADR-0024 PQ policy.
func BuildClientTLSConfig(
	cfg svccfg.UpstreamClientsConfig,
	serverCfg sharedcfg.ServerConfig,
	encCfg sharedcfg.EncryptionConfig,
) grpcutil.TLSConfig {
	tlsCfg := grpcutil.TLSConfigFromServerConfig(serverCfg)
	if cfg.ClientTLSEnabled != nil {
		tlsCfg.Enabled = *cfg.ClientTLSEnabled
	}
	if cfg.ClientMTLSEnabled != nil {
		tlsCfg.MTLSEnabled = *cfg.ClientMTLSEnabled
	}
	if strings.TrimSpace(cfg.ClientTLSMinVersion) != "" {
		tlsCfg.MinVersion = cfg.ClientTLSMinVersion
	}
	if strings.TrimSpace(cfg.ClientTLSCertFile) != "" {
		tlsCfg.CertFile = cfg.ClientTLSCertFile
	}
	if strings.TrimSpace(cfg.ClientTLSKeyFile) != "" {
		tlsCfg.KeyFile = cfg.ClientTLSKeyFile
	}
	if strings.TrimSpace(cfg.ClientTLSCAFile) != "" {
		tlsCfg.CAFile = cfg.ClientTLSCAFile
	}
	if strings.TrimSpace(cfg.ClientTLSServerName) != "" {
		tlsCfg.ServerName = cfg.ClientTLSServerName
	}
	requirePQ := encCfg.TLSRequirePQ
	tlsCfg.RequirePQ = &requirePQ
	tlsCfg.AllowPureMLKEM1024 = encCfg.TLSAllowPureMLKEM1024
	return tlsCfg
}

// DialGRPCClient dials an internal mTLS gRPC target via [grpcutil.NewClient].
func DialGRPCClient(
	target string,
	env sharedcfg.Environment,
	serviceVersion string,
	callTimeout time.Duration,
	tlsCfg grpcutil.TLSConfig,
	rt *telemetry.Runtime,
) (*grpc.ClientConn, error) {
	var opts []grpcutil.ClientOption
	if rt != nil {
		opts = append(opts, grpcutil.WithClientTelemetry(rt))
	}
	return grpcutil.NewClient(grpcutil.ClientConfig{
		Target:         strings.TrimSpace(target),
		Environment:    env,
		ServiceVersion: serviceVersion,
		TLS:            tlsCfg,
		DefaultTimeout: callTimeout,
	}, opts...)
}

// UserAdminAuthorizer adapts [useradminv1.AuthorizationServiceClient] to
// [Authorizer].
type UserAdminAuthorizer struct {
	client useradminv1.AuthorizationServiceClient
}

// NewUserAdminAuthorizer constructs a synchronous [UserAdminAuthorizer].
func NewUserAdminAuthorizer(client useradminv1.AuthorizationServiceClient) (*UserAdminAuthorizer, error) {
	if client == nil {
		return nil, fmt.Errorf("%w: user-admin AuthorizationServiceClient is nil", domain.ErrInvalidArgument)
	}
	return &UserAdminAuthorizer{client: client}, nil
}

// AuthorizeAction verifies caller session status, role exclusivity, and MFA
// compliance synchronously against user-admin.
func (a *UserAdminAuthorizer) AuthorizeAction(
	ctx context.Context,
	actor domain.Actor,
	action useradminv1.AuthorizationAction,
	targetResourceID *uuid.UUID,
	requireMFA bool,
) (domain.Role, error) {
	if a == nil || a.client == nil {
		return "", fmt.Errorf("%w: authorizer is not initialized", domain.ErrFailedPrecondition)
	}
	if actor.UserID.IsNil() {
		return "", fmt.Errorf("%w: actor.user_id is required", domain.ErrUnauthenticated)
	}

	req := &useradminv1.AuthorizeActionRequest{
		Actor:      actorToProto(actor),
		Action:     action,
		RequireMfa: requireMFA,
	}
	if targetResourceID != nil && !targetResourceID.IsNil() {
		req.TargetResourceId = toProtoUUID(*targetResourceID)
	}

	resp, err := a.client.AuthorizeAction(ctx, req)
	if err != nil {
		switch status.Code(err) {
		case codes.Unauthenticated:
			return "", fmt.Errorf("%w: %w", domain.ErrUnauthenticated, err)
		case codes.PermissionDenied:
			return "", fmt.Errorf("%w: %w", domain.ErrPermissionDenied, err)
		case codes.InvalidArgument:
			return "", fmt.Errorf("%w: %w", domain.ErrInvalidArgument, err)
		default:
			return "", fmt.Errorf("authorize action %s via user-admin: %w", action.String(), err)
		}
	}

	if !resp.GetAllowed() {
		code := strings.ToUpper(strings.TrimSpace(resp.GetDenialCode()))
		switch {
		case strings.Contains(code, "UNAUTHENTICATED") || strings.Contains(code, "SESSION"):
			return "", fmt.Errorf("%w: authorization denied (%s)", domain.ErrUnauthenticated, code)
		default:
			return "", fmt.Errorf("%w: authorization denied (%s)", domain.ErrPermissionDenied, code)
		}
	}

	resolved, err := roleFromProto(resp.GetResolvedRole())
	if err != nil {
		return "", fmt.Errorf("%w: %w", domain.ErrPermissionDenied, err)
	}
	return resolved, nil
}

// UserAdminGdprAckClient adapts [useradminv1.GdprServiceClient] to
// [GdprAckClient].
type UserAdminGdprAckClient struct {
	client useradminv1.GdprServiceClient
}

// NewUserAdminGdprAckClient constructs a [UserAdminGdprAckClient].
func NewUserAdminGdprAckClient(client useradminv1.GdprServiceClient) (*UserAdminGdprAckClient, error) {
	if client == nil {
		return nil, fmt.Errorf("%w: user-admin GdprServiceClient is nil", domain.ErrInvalidArgument)
	}
	return &UserAdminGdprAckClient{client: client}, nil
}

// RecordErasureAck submits a GDPR Art. 19 acknowledgment to user-admin.
func (c *UserAdminGdprAckClient) RecordErasureAck(
	ctx context.Context,
	requestID uuid.UUID,
	userID uuid.UUID,
	serviceVersion string,
	correlationID uuid.CorrelationID,
) error {
	if c == nil || c.client == nil {
		return fmt.Errorf("%w: gdpr ack client is not initialized", domain.ErrFailedPrecondition)
	}
	_, err := c.client.RecordRecipientErasureAck(ctx, &useradminv1.RecordRecipientErasureAckRequest{
		RequestId:               toProtoUUID(requestID),
		UserId:                  toProtoUUID(userID),
		RecipientService:        eventProducerService,
		Status:                  useradminv1.GdprRecipientAckStatus_GDPR_RECIPIENT_ACK_STATUS_ACKNOWLEDGED,
		RecipientServiceVersion: serviceVersion,
		CorrelationId:           toProtoUUID(correlationID.UUID()),
	})
	if err != nil {
		return fmt.Errorf("record gdpr recipient erasure ack: %w", err)
	}
	return nil
}

// ChatWorldRegistryPortalFetcher fetches sanitized non-PII World Chat Server
// directory summaries from chat-world-registry for /portal/worlds snapshots.
type ChatWorldRegistryPortalFetcher struct {
	client chatv1.ChatWorldRegistryServiceClient
}

// NewChatWorldRegistryPortalFetcher constructs a [ChatWorldRegistryPortalFetcher].
func NewChatWorldRegistryPortalFetcher(client chatv1.ChatWorldRegistryServiceClient) (*ChatWorldRegistryPortalFetcher, error) {
	if client == nil {
		return nil, fmt.Errorf("%w: ChatWorldRegistryServiceClient is nil", domain.ErrInvalidArgument)
	}
	return &ChatWorldRegistryPortalFetcher{client: client}, nil
}

// FetchWidgetPayload implements [PortalWidgetFetcher] for
// [domain.PortalWidgetWorldChatDirectory].
func (f *ChatWorldRegistryPortalFetcher) FetchWidgetPayload(
	ctx context.Context,
	widgetKey domain.PortalWidgetKey,
	_ uuid.CorrelationID,
) (string, string, []byte, error) {
	if f == nil || f.client == nil {
		return "", "", nil, fmt.Errorf("%w: chat world registry fetcher is not initialized", domain.ErrFailedPrecondition)
	}
	if widgetKey != domain.PortalWidgetWorldChatDirectory {
		return "", "", nil, fmt.Errorf("%w: unsupported widget key %s", domain.ErrInvalidArgument, widgetKey)
	}

	resp, err := f.client.ListWorldServers(ctx, &chatv1.ListWorldServersRequest{
		Page: &commonv1.PageRequest{PageSize: 50},
	})
	if err != nil {
		return "", "", nil, fmt.Errorf("fetch world chat directory from chat-world-registry: %w", err)
	}

	type worldSummary struct {
		WorldServerID  string `json:"world_server_id"`
		Slug           string `json:"slug"`
		Name           string `json:"name"`
		Category       string `json:"category"`
		LanguageCode   string `json:"language_code"`
		Region         string `json:"region"`
		Status         string `json:"status"`
		PopulationBand string `json:"population_band"`
	}

	items := make([]worldSummary, 0, len(resp.GetServers()))
	for _, srv := range resp.GetServers() {
		items = append(items, worldSummary{
			WorldServerID:  srv.GetWorldServerId().GetValue(),
			Slug:           srv.GetSlug(),
			Name:           srv.GetDisplayName(),
			Category:       srv.GetCategory().String(),
			LanguageCode:   srv.GetLanguage(),
			Region:         srv.GetRegion(),
			Status:         srv.GetStatus().String(),
			PopulationBand: srv.GetPopulationBand().String(),
		})
	}
	payload, err := json.Marshal(map[string]any{
		"servers": items,
		"count":   len(items),
	})
	if err != nil {
		return "", "", nil, fmt.Errorf("marshal world chat directory snapshot: %w", err)
	}
	ver := strings.TrimSpace(resp.GetServiceVersion())
	if ver == "" {
		ver = "0.1.0"
	}
	return "chat-world-registry", ver, payload, nil
}

func actorToProto(actor domain.Actor) *commonv1.ActorContext {
	out := &commonv1.ActorContext{
		UserId:                  toProtoUUID(actor.UserID.UUID()),
		Role:                    roleToProto(actor.Role),
		SessionId:               toProtoUUID(actor.SessionID),
		MfaVerified:             actor.MFAVerified,
		BootstrapOnboardingOnly: actor.BootstrapOnboardingOnly,
		CorrelationId:           toProtoUUID(actor.CorrelationID.UUID()),
	}
	if actor.MFAVerifiedAt != nil {
		out.MfaVerifiedAt = timestamppb.New(actor.MFAVerifiedAt.UTC())
	}
	return out
}

func roleToProto(role domain.Role) commonv1.Role {
	switch role {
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

func roleFromProto(role commonv1.Role) (domain.Role, error) {
	switch role {
	case commonv1.Role_ROLE_PLAYER:
		return domain.RolePlayer, nil
	case commonv1.Role_ROLE_GAME_MASTER:
		return domain.RoleGameMaster, nil
	case commonv1.Role_ROLE_SYSTEM_ADMIN:
		return domain.RoleSystemAdmin, nil
	case commonv1.Role_ROLE_SCIENTIST:
		return domain.RoleScientist, nil
	default:
		return "", fmt.Errorf("%w: unspecified proto role", domain.ErrInvalidArgument)
	}
}
