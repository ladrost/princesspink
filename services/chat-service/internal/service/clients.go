// SPDX-License-Identifier: BSD-3-Clause

package service

import (
	"cmp"
	"context"
	"fmt"
	"strings"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	sharedcfg "github.com/ladrost/princesspink/libs/config"
	chatv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/chat/v1"
	commonv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/common/v1"
	useradminv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/useradmin/v1"
	"github.com/ladrost/princesspink/libs/proto/grpcutil"
	"github.com/ladrost/princesspink/libs/telemetry"
	"github.com/ladrost/princesspink/libs/uuid"
	svccfg "github.com/ladrost/princesspink/services/chat-service/internal/config"
	"github.com/ladrost/princesspink/services/chat-service/internal/domain"
	"github.com/ladrost/princesspink/services/chat-service/internal/repository"
)

const maxGroupPages = 50

// BuildClientTLSConfig derives outbound gRPC [grpcutil.TLSConfig] from explicit
// client overrides falling back to server mTLS paths and ADR-0024 PQ policy.
func BuildClientTLSConfig(
	cfg svccfg.UpstreamClientsConfig,
	serverCfg sharedcfg.ServerConfig,
	encCfg sharedcfg.EncryptionConfig,
) grpcutil.TLSConfig {
	base := grpcutil.TLSConfigFromServerConfig(serverCfg)
	base.Enabled = pickBoolOverride(cfg.ClientTLSEnabled, base.Enabled)
	base.MTLSEnabled = pickBoolOverride(cfg.ClientMTLSEnabled, base.MTLSEnabled)
	base.MinVersion = cmp.Or(strings.TrimSpace(cfg.ClientTLSMinVersion), base.MinVersion)
	base.CertFile = cmp.Or(strings.TrimSpace(cfg.ClientTLSCertFile), base.CertFile)
	base.KeyFile = cmp.Or(strings.TrimSpace(cfg.ClientTLSKeyFile), base.KeyFile)
	base.CAFile = cmp.Or(strings.TrimSpace(cfg.ClientTLSCAFile), base.CAFile)
	base.ServerName = cmp.Or(strings.TrimSpace(cfg.ClientTLSServerName), base.ServerName)
	pqPolicy := encCfg.TLSRequirePQ
	base.RequirePQ = &pqPolicy
	base.AllowPureMLKEM1024 = encCfg.TLSAllowPureMLKEM1024
	return base
}

func pickBoolOverride(override *bool, fallback bool) bool {
	if override == nil {
		return fallback
	}
	return *override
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

// UserAdminAuthorizer adapts [useradminv1.AuthorizationServiceClient] to [Authorizer].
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

// AuthorizeAction verifies caller session status, RBAC role exclusivity, and
// optional Group membership or managing-GM rights synchronously against user-admin.
func (a *UserAdminAuthorizer) AuthorizeAction(
	ctx context.Context,
	actor domain.Actor,
	action useradminv1.AuthorizationAction,
	groupID *uuid.GroupID,
	targetResourceID *uuid.UUID,
	requireMFA bool,
) (AuthorizationDecision, error) {
	if a == nil || a.client == nil {
		return AuthorizationDecision{}, fmt.Errorf("%w: authorizer is not initialized", domain.ErrFailedPrecondition)
	}
	if actor.UserID.IsNil() {
		return AuthorizationDecision{}, fmt.Errorf("%w: actor.user_id is required", domain.ErrUnauthenticated)
	}

	req := &useradminv1.AuthorizeActionRequest{
		Actor:      actorToProto(actor),
		Action:     action,
		RequireMfa: requireMFA,
	}
	if groupID != nil && !groupID.IsNil() {
		req.GroupId = toProtoUUID(groupID.UUID())
	}
	if targetResourceID != nil && !targetResourceID.IsNil() {
		req.TargetResourceId = toProtoUUID(*targetResourceID)
	}

	resp, err := a.client.AuthorizeAction(ctx, req)
	if err != nil {
		switch status.Code(err) {
		case codes.Unauthenticated:
			return AuthorizationDecision{}, fmt.Errorf("%w: %w", domain.ErrUnauthenticated, err)
		case codes.PermissionDenied:
			return AuthorizationDecision{}, fmt.Errorf("%w: %w", domain.ErrPermissionDenied, err)
		case codes.InvalidArgument:
			return AuthorizationDecision{}, fmt.Errorf("%w: %w", domain.ErrInvalidArgument, err)
		default:
			return AuthorizationDecision{}, fmt.Errorf("authorize action %s via user-admin: %w", action.String(), err)
		}
	}

	if !resp.GetAllowed() {
		code := strings.ToUpper(strings.TrimSpace(resp.GetDenialCode()))
		switch {
		case strings.Contains(code, "UNAUTHENTICATED") || strings.Contains(code, "SESSION"):
			return AuthorizationDecision{}, fmt.Errorf("%w: authorization denied (%s)", domain.ErrUnauthenticated, code)
		default:
			return AuthorizationDecision{}, fmt.Errorf("%w: authorization denied (%s)", domain.ErrPermissionDenied, code)
		}
	}

	resolved, err := roleFromProto(resp.GetResolvedRole())
	if err != nil {
		return AuthorizationDecision{}, fmt.Errorf("%w: %w", domain.ErrPermissionDenied, err)
	}
	return AuthorizationDecision{
		Role:        resolved,
		GroupStatus: groupStatusFromProto(resp.GetResolvedGroupStatus()),
	}, nil
}

// UserAdminGroupReader adapts [useradminv1.GroupServiceClient] to
// [GroupMembershipReader] for enforcing Group channel isolation in ListUserChannels.
type UserAdminGroupReader struct {
	client useradminv1.GroupServiceClient
}

// NewUserAdminGroupReader constructs a [UserAdminGroupReader].
func NewUserAdminGroupReader(client useradminv1.GroupServiceClient) (*UserAdminGroupReader, error) {
	if client == nil {
		return nil, fmt.Errorf("%w: user-admin GroupServiceClient is nil", domain.ErrInvalidArgument)
	}
	return &UserAdminGroupReader{client: client}, nil
}

// ListAccessibleGroupIDs returns all Group IDs where actor is an active member
// or managing Game Master.
func (r *UserAdminGroupReader) ListAccessibleGroupIDs(ctx context.Context, actor domain.Actor) ([]uuid.GroupID, error) {
	if r == nil || r.client == nil {
		return nil, fmt.Errorf("%w: group membership reader is not initialized", domain.ErrFailedPrecondition)
	}
	if actor.UserID.IsNil() {
		return nil, fmt.Errorf("%w: actor.user_id is required", domain.ErrUnauthenticated)
	}

	var (
		ids    []uuid.GroupID
		cursor string
	)
	for range maxGroupPages {
		resp, err := r.client.ListUserGroups(ctx, &useradminv1.ListUserGroupsRequest{
			Actor: actorToProto(actor),
			Page: &commonv1.PageRequest{
				PageSize: 100,
				Cursor:   cursor,
			},
		})
		if err != nil {
			switch status.Code(err) {
			case codes.Unauthenticated:
				return nil, fmt.Errorf("%w: %w", domain.ErrUnauthenticated, err)
			case codes.PermissionDenied:
				return nil, fmt.Errorf("%w: %w", domain.ErrPermissionDenied, err)
			default:
				return nil, fmt.Errorf("list accessible user groups via user-admin: %w", err)
			}
		}
		for _, g := range resp.GetGroups() {
			gid, gidErr := uuid.ParseGroupID(g.GetGroupId().GetValue())
			if gidErr != nil {
				return nil, fmt.Errorf("parse user-admin group_id: %w", gidErr)
			}
			ids = append(ids, gid)
		}
		pageInfo := resp.GetPageInfo()
		if pageInfo == nil || !pageInfo.GetHasMore() || pageInfo.GetNextCursor() == "" {
			break
		}
		cursor = pageInfo.GetNextCursor()
	}
	return ids, nil
}

// UserAdminGdprAckClient adapts [useradminv1.GdprServiceClient] to [GdprAckClient].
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
	req := buildRecipientAckRequest(requestID, userID, serviceVersion, correlationID)
	if _, err := c.client.RecordRecipientErasureAck(ctx, req); err != nil {
		return fmt.Errorf("record gdpr recipient erasure ack: %w", err)
	}
	return nil
}

func buildRecipientAckRequest(
	requestID uuid.UUID,
	userID uuid.UUID,
	serviceVersion string,
	correlationID uuid.CorrelationID,
) *useradminv1.RecordRecipientErasureAckRequest {
	return &useradminv1.RecordRecipientErasureAckRequest{
		CorrelationId:           toProtoUUID(correlationID.UUID()),
		RecipientService:        eventProducerService,
		RecipientServiceVersion: serviceVersion,
		RequestId:               toProtoUUID(requestID),
		Status:                  useradminv1.GdprRecipientAckStatus_GDPR_RECIPIENT_ACK_STATUS_ACKNOWLEDGED,
		UserId:                  toProtoUUID(userID),
	}
}

// ChatWorldRegistryClient adapts [chatv1.ChatWorldRegistryServiceClient] to
// [WorldDirectoryClient].
type ChatWorldRegistryClient struct {
	client chatv1.ChatWorldRegistryServiceClient
}

// NewChatWorldRegistryClient constructs a [ChatWorldRegistryClient].
func NewChatWorldRegistryClient(client chatv1.ChatWorldRegistryServiceClient) (*ChatWorldRegistryClient, error) {
	if client == nil {
		return nil, fmt.Errorf("%w: ChatWorldRegistryServiceClient is nil", domain.ErrInvalidArgument)
	}
	return &ChatWorldRegistryClient{client: client}, nil
}

// GetWorldServer fetches metadata and global_channel_id for worldServerID.
func (c *ChatWorldRegistryClient) GetWorldServer(ctx context.Context, worldServerID uuid.UUID, corrID uuid.CorrelationID) (domain.WorldServer, error) {
	if c == nil || c.client == nil {
		return domain.WorldServer{}, fmt.Errorf("%w: world directory client is not initialized", domain.ErrFailedPrecondition)
	}
	req := &chatv1.GetWorldServerRequest{
		WorldServerId: toProtoUUID(worldServerID),
	}
	if !corrID.IsNil() {
		req.CorrelationId = toProtoUUID(corrID.UUID())
	}
	resp, err := c.client.GetWorldServer(ctx, req)
	if err != nil {
		return domain.WorldServer{}, mapUpstreamGRPCError("get world server", err)
	}
	return worldServerFromProto(resp.GetServer())
}

// RecommendWorldServer selects an eligible ONLINE/HIGH_LOAD World Chat Server.
func (c *ChatWorldRegistryClient) RecommendWorldServer(ctx context.Context, userID uuid.UserID, corrID uuid.CorrelationID) (domain.WorldServer, error) {
	if c == nil || c.client == nil {
		return domain.WorldServer{}, fmt.Errorf("%w: world directory client is not initialized", domain.ErrFailedPrecondition)
	}
	resp, err := c.client.RecommendWorldServer(ctx, &chatv1.RecommendWorldServerRequest{
		UserId:        toProtoUUID(userID.UUID()),
		CorrelationId: toProtoUUID(corrID.UUID()),
	})
	if err != nil {
		return domain.WorldServer{}, mapUpstreamGRPCError("recommend world server", err)
	}
	return worldServerFromProto(resp.GetServer())
}

// AdjustOccupancy adjusts connected session occupancy on chat-world-registry.
func (c *ChatWorldRegistryClient) AdjustOccupancy(ctx context.Context, worldServerID uuid.UUID, delta int32, corrID uuid.CorrelationID) error {
	if c == nil || c.client == nil {
		return fmt.Errorf("%w: world directory client is not initialized", domain.ErrFailedPrecondition)
	}
	if delta == 0 || worldServerID.IsNil() {
		return nil
	}
	_, err := c.client.UpdateWorldServerOccupancy(ctx, &chatv1.UpdateWorldServerOccupancyRequest{
		WorldServerId:  toProtoUUID(worldServerID),
		OccupancyDelta: delta,
		CorrelationId:  toProtoUUID(corrID.UUID()),
	})
	if err != nil {
		return mapUpstreamGRPCError("update world server occupancy", err)
	}
	return nil
}

// LocalPostgresWorldDirectory provides a read-only SQL fallback over
// chat.world_servers strictly for local environments where
// CHAT_WORLD_REGISTRY_GRPC_TARGET is omitted.
type LocalPostgresWorldDirectory struct {
	repo *repository.ChatRepository
}

// NewLocalPostgresWorldDirectory constructs a local fallback [WorldDirectoryClient].
func NewLocalPostgresWorldDirectory(repo *repository.ChatRepository) (*LocalPostgresWorldDirectory, error) {
	if repo == nil {
		return nil, fmt.Errorf("%w: chat repository is nil", domain.ErrInvalidArgument)
	}
	return &LocalPostgresWorldDirectory{repo: repo}, nil
}

// GetWorldServer fetches metadata from chat.world_servers.
func (d *LocalPostgresWorldDirectory) GetWorldServer(ctx context.Context, worldServerID uuid.UUID, _ uuid.CorrelationID) (domain.WorldServer, error) {
	return d.repo.GetWorldServerByID(ctx, worldServerID)
}

// RecommendWorldServer picks the least-loaded open realm from chat.world_servers.
func (d *LocalPostgresWorldDirectory) RecommendWorldServer(ctx context.Context, _ uuid.UserID, _ uuid.CorrelationID) (domain.WorldServer, error) {
	return d.repo.RecommendOnlineWorldServer(ctx)
}

// AdjustOccupancy is a no-op in read-only local fallback mode because
// chat_service_app holds SELECT-only privileges on chat.world_servers.
func (d *LocalPostgresWorldDirectory) AdjustOccupancy(context.Context, uuid.UUID, int32, uuid.CorrelationID) error {
	return nil
}

// FailClosedAuthorizer denies every authorization check when USER_ADMIN_GRPC_TARGET
// is not configured.
type FailClosedAuthorizer struct{}

// AuthorizeAction always returns [domain.ErrPermissionDenied].
func (FailClosedAuthorizer) AuthorizeAction(
	context.Context,
	domain.Actor,
	useradminv1.AuthorizationAction,
	*uuid.GroupID,
	*uuid.UUID,
	bool,
) (AuthorizationDecision, error) {
	return AuthorizationDecision{}, fmt.Errorf("%w: USER_ADMIN_GRPC_TARGET is not configured", domain.ErrPermissionDenied)
}

// FailClosedGroupReader denies Group membership queries when USER_ADMIN_GRPC_TARGET
// is not configured.
type FailClosedGroupReader struct{}

// ListAccessibleGroupIDs always returns [domain.ErrPermissionDenied].
func (FailClosedGroupReader) ListAccessibleGroupIDs(context.Context, domain.Actor) ([]uuid.GroupID, error) {
	return nil, fmt.Errorf("%w: USER_ADMIN_GRPC_TARGET is not configured", domain.ErrPermissionDenied)
}

// UnconfiguredGdprAckClient fails closed if GDPR acknowledgment dispatch is
// attempted without USER_ADMIN_GRPC_TARGET.
type UnconfiguredGdprAckClient struct{}

// RecordErasureAck returns [domain.ErrFailedPrecondition].
func (UnconfiguredGdprAckClient) RecordErasureAck(context.Context, uuid.UUID, uuid.UUID, string, uuid.CorrelationID) error {
	return fmt.Errorf("%w: USER_ADMIN_GRPC_TARGET is not configured for Art. 19 acks", domain.ErrFailedPrecondition)
}

func mapUpstreamGRPCError(op string, err error) error {
	switch status.Code(err) {
	case codes.NotFound:
		return fmt.Errorf("%w: %s: %w", domain.ErrNotFound, op, err)
	case codes.InvalidArgument:
		return fmt.Errorf("%w: %s: %w", domain.ErrInvalidArgument, op, err)
	case codes.FailedPrecondition:
		return fmt.Errorf("%w: %s: %w", domain.ErrFailedPrecondition, op, err)
	case codes.PermissionDenied:
		return fmt.Errorf("%w: %s: %w", domain.ErrPermissionDenied, op, err)
	default:
		return fmt.Errorf("%s via chat-world-registry: %w", op, err)
	}
}

func actorToProto(actor domain.Actor) *commonv1.ActorContext {
	return &commonv1.ActorContext{
		UserId:        toProtoUUID(actor.UserID.UUID()),
		Role:          roleToProto(actor.Role),
		SessionId:     toProtoUUID(actor.SessionID),
		MfaVerified:   actor.MFAVerified,
		CorrelationId: toProtoUUID(actor.CorrelationID.UUID()),
	}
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

func groupStatusFromProto(gs useradminv1.GroupStatus) *domain.GroupStatus {
	var out domain.GroupStatus
	switch gs {
	case useradminv1.GroupStatus_GROUP_STATUS_LOBBY:
		out = domain.GroupStatusLobby
	case useradminv1.GroupStatus_GROUP_STATUS_ACTIVE:
		out = domain.GroupStatusActive
	case useradminv1.GroupStatus_GROUP_STATUS_PAUSED_NO_GM:
		out = domain.GroupStatusPausedNoGM
	case useradminv1.GroupStatus_GROUP_STATUS_ARCHIVED:
		out = domain.GroupStatusArchived
	default:
		return nil
	}
	return &out
}

func worldServerFromProto(pb *chatv1.WorldServer) (domain.WorldServer, error) {
	if pb == nil {
		return domain.WorldServer{}, fmt.Errorf("%w: missing WorldServer payload", domain.ErrFailedPrecondition)
	}
	id, err := uuid.ParseNonNil(pb.GetWorldServerId().GetValue())
	if err != nil {
		return domain.WorldServer{}, fmt.Errorf("parse world_server_id: %w", err)
	}
	var globalChID *uuid.UUID
	if rawCh := pb.GetGlobalChannelId().GetValue(); rawCh != "" {
		chID, chErr := uuid.ParseNonNil(rawCh)
		if chErr != nil {
			return domain.WorldServer{}, fmt.Errorf("parse global_channel_id: %w", chErr)
		}
		globalChID = &chID
	}
	return domain.WorldServer{
		ID:              id,
		Slug:            pb.GetSlug(),
		DisplayName:     pb.GetDisplayName(),
		Region:          pb.GetRegion(),
		Language:        pb.GetLanguage(),
		Category:        worldCategoryFromProto(pb.GetCategory()),
		Status:          worldStatusFromProto(pb.GetStatus()),
		MaxCapacity:     pb.GetMaxCapacity(),
		ActiveOccupancy: pb.GetActiveOccupancy(),
		PopulationBand:  populationBandFromProto(pb.GetPopulationBand()),
		GlobalChannelID: globalChID,
		CreatedAt:       pb.GetCreatedAt().AsTime().UTC(),
		UpdatedAt:       pb.GetUpdatedAt().AsTime().UTC(),
	}, nil
}

func worldCategoryFromProto(c chatv1.WorldServerCategory) domain.WorldServerCategory {
	switch c {
	case chatv1.WorldServerCategory_WORLD_SERVER_CATEGORY_GENERAL:
		return domain.WorldServerCategoryGeneral
	case chatv1.WorldServerCategory_WORLD_SERVER_CATEGORY_ROLEPLAY:
		return domain.WorldServerCategoryRoleplay
	case chatv1.WorldServerCategory_WORLD_SERVER_CATEGORY_SCIENCE:
		return domain.WorldServerCategoryScience
	case chatv1.WorldServerCategory_WORLD_SERVER_CATEGORY_NEWCOMER:
		return domain.WorldServerCategoryNewcomer
	default:
		return ""
	}
}

func worldStatusFromProto(s chatv1.WorldServerStatus) domain.WorldServerStatus {
	switch s {
	case chatv1.WorldServerStatus_WORLD_SERVER_STATUS_ONLINE:
		return domain.WorldServerStatusOnline
	case chatv1.WorldServerStatus_WORLD_SERVER_STATUS_HIGH_LOAD:
		return domain.WorldServerStatusHighLoad
	case chatv1.WorldServerStatus_WORLD_SERVER_STATUS_FULL:
		return domain.WorldServerStatusFull
	case chatv1.WorldServerStatus_WORLD_SERVER_STATUS_MAINTENANCE:
		return domain.WorldServerStatusMaintenance
	case chatv1.WorldServerStatus_WORLD_SERVER_STATUS_DRAINING:
		return domain.WorldServerStatusDraining
	default:
		return ""
	}
}

func populationBandFromProto(b chatv1.PopulationBand) domain.PopulationBand {
	switch b {
	case chatv1.PopulationBand_POPULATION_BAND_LOW:
		return domain.PopulationBandLow
	case chatv1.PopulationBand_POPULATION_BAND_MEDIUM:
		return domain.PopulationBandMedium
	case chatv1.PopulationBand_POPULATION_BAND_HIGH:
		return domain.PopulationBandHigh
	case chatv1.PopulationBand_POPULATION_BAND_FULL:
		return domain.PopulationBandFull
	default:
		return ""
	}
}
