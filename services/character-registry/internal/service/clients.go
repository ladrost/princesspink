// SPDX-License-Identifier: BSD-3-Clause

package service

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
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
	svccfg "github.com/ladrost/princesspink/services/character-registry/internal/config"
	"github.com/ladrost/princesspink/services/character-registry/internal/domain"
	"github.com/ladrost/princesspink/services/character-registry/internal/repository"
)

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

// userAdminAuthorizer adapts [useradminv1.AuthorizationServiceClient] to [Authorizer].
type userAdminAuthorizer struct {
	client useradminv1.AuthorizationServiceClient
}

// NewUserAdminAuthorizer constructs a synchronous [Authorizer] backed by user-admin.
func NewUserAdminAuthorizer(client useradminv1.AuthorizationServiceClient) (Authorizer, error) {
	if client == nil {
		return nil, fmt.Errorf("%w: user-admin AuthorizationServiceClient is nil", domain.ErrInvalidArgument)
	}
	return &userAdminAuthorizer{client: client}, nil
}

// AuthorizeAction verifies caller session status, RBAC role exclusivity, MFA,
// and optional Group membership or managing-GM rights synchronously via user-admin.
func (a *userAdminAuthorizer) AuthorizeAction(
	ctx context.Context,
	actor domain.Actor,
	action useradminv1.AuthorizationAction,
	groupID *uuid.UUID,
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
		req.GroupId = toProtoUUID(*groupID)
	}
	if targetResourceID != nil && !targetResourceID.IsNil() {
		req.TargetResourceId = toProtoUUID(*targetResourceID)
	}

	resp, err := a.client.AuthorizeAction(ctx, req)
	if err != nil {
		return AuthorizationDecision{}, mapUpstreamGRPCError("authorize action via user-admin", err)
	}
	role, roleErr := roleFromProto(resp.GetResolvedRole())
	if roleErr != nil {
		role = actor.Role
	}
	return AuthorizationDecision{
		Allowed:             resp.GetAllowed(),
		DenialCode:          resp.GetDenialCode(),
		ResolvedRole:        role,
		ResolvedGroupStatus: resp.GetResolvedGroupStatus().String(),
	}, nil
}

// AuthorizeSimulationStart synchronously delegates Concept §2.10 pair initiation
// authority checks to user-admin.AuthorizationService.
func (a *userAdminAuthorizer) AuthorizeSimulationStart(
	ctx context.Context,
	actor domain.Actor,
	scope domain.SimulationScope,
	groupID *uuid.UUID,
	maleCharID, femaleCharID uuid.UUID,
) (AuthorizationDecision, error) {
	if a == nil || a.client == nil {
		return AuthorizationDecision{}, fmt.Errorf("%w: authorizer is not initialized", domain.ErrFailedPrecondition)
	}
	if actor.UserID.IsNil() {
		return AuthorizationDecision{}, fmt.Errorf("%w: actor.user_id is required", domain.ErrUnauthenticated)
	}

	protoScope := commonv1.SimulationScope_SIMULATION_SCOPE_UNSPECIFIED
	switch scope {
	case domain.SimulationScopeGroup:
		protoScope = commonv1.SimulationScope_SIMULATION_SCOPE_GROUP
	case domain.SimulationScopePlayerStandalone:
		protoScope = commonv1.SimulationScope_SIMULATION_SCOPE_PLAYER_STANDALONE
	}

	req := &useradminv1.AuthorizeSimulationStartRequest{
		Actor:             actorToProto(actor),
		Scope:             protoScope,
		MaleCharacterId:   toProtoUUID(maleCharID),
		FemaleCharacterId: toProtoUUID(femaleCharID),
	}
	if groupID != nil && !groupID.IsNil() {
		req.GroupId = toProtoUUID(*groupID)
	}

	resp, err := a.client.AuthorizeSimulationStart(ctx, req)
	if err != nil {
		return AuthorizationDecision{}, mapUpstreamGRPCError("authorize simulation start via user-admin", err)
	}
	return AuthorizationDecision{
		Allowed:      resp.GetAllowed(),
		DenialCode:   resp.GetDenialCode(),
		ResolvedRole: actor.Role,
	}, nil
}

// FailClosedAuthorizer denies every authorization check when USER_ADMIN_GRPC_TARGET
// is unconfigured in production server startup.
type FailClosedAuthorizer struct{}

// AuthorizeAction fails closed with ErrFailedPrecondition.
func (FailClosedAuthorizer) AuthorizeAction(
	_ context.Context,
	_ domain.Actor,
	_ useradminv1.AuthorizationAction,
	_ *uuid.UUID,
	_ *uuid.UUID,
	_ bool,
) (AuthorizationDecision, error) {
	return AuthorizationDecision{}, fmt.Errorf("%w: USER_ADMIN_GRPC_TARGET is not configured", domain.ErrFailedPrecondition)
}

// AuthorizeSimulationStart fails closed with ErrFailedPrecondition.
func (FailClosedAuthorizer) AuthorizeSimulationStart(
	_ context.Context,
	_ domain.Actor,
	_ domain.SimulationScope,
	_ *uuid.UUID,
	_, _ uuid.UUID,
) (AuthorizationDecision, error) {
	return AuthorizationDecision{}, fmt.Errorf("%w: USER_ADMIN_GRPC_TARGET is not configured", domain.ErrFailedPrecondition)
}

// localRBACAuthorizer performs structural actor checks when RegistryService is
// instantiated without an external Authorizer in isolated test harnesses.
type localRBACAuthorizer struct{}

func (localRBACAuthorizer) AuthorizeAction(
	_ context.Context,
	actor domain.Actor,
	_ useradminv1.AuthorizationAction,
	_ *uuid.UUID,
	_ *uuid.UUID,
	requireMFA bool,
) (AuthorizationDecision, error) {
	if actor.UserID.IsNil() {
		return AuthorizationDecision{}, fmt.Errorf("%w: actor.user_id is required", domain.ErrUnauthenticated)
	}
	switch actor.Role {
	case domain.RolePlayer, domain.RoleGameMaster:
	case domain.RoleSystemAdmin:
		return AuthorizationDecision{Allowed: false, DenialCode: "SYSTEM_ADMIN_EXCLUSIVE_NO_GAMEPLAY", ResolvedRole: actor.Role}, nil
	case domain.RoleScientist:
		return AuthorizationDecision{Allowed: false, DenialCode: "SCIENTIST_READ_ONLY_DENIED", ResolvedRole: actor.Role}, nil
	default:
		return AuthorizationDecision{Allowed: false, DenialCode: "ROLE_NOT_AUTHORIZED", ResolvedRole: actor.Role}, nil
	}
	if requireMFA && !actor.MFAVerified {
		return AuthorizationDecision{Allowed: false, DenialCode: "MFA_REQUIRED", ResolvedRole: actor.Role}, nil
	}
	return AuthorizationDecision{Allowed: true, ResolvedRole: actor.Role}, nil
}

func (localRBACAuthorizer) AuthorizeSimulationStart(
	_ context.Context,
	actor domain.Actor,
	scope domain.SimulationScope,
	groupID *uuid.UUID,
	_, _ uuid.UUID,
) (AuthorizationDecision, error) {
	if actor.UserID.IsNil() {
		return AuthorizationDecision{}, fmt.Errorf("%w: actor.user_id is required", domain.ErrUnauthenticated)
	}
	switch actor.Role {
	case domain.RoleScientist:
		return AuthorizationDecision{Allowed: false, DenialCode: "SCIENTIST_SIMULATION_FORBIDDEN", ResolvedRole: actor.Role}, nil
	case domain.RoleSystemAdmin:
		return AuthorizationDecision{Allowed: false, DenialCode: "SYSTEM_ADMIN_EXCLUSIVE_NO_GAMEPLAY", ResolvedRole: actor.Role}, nil
	case domain.RolePlayer, domain.RoleGameMaster:
	default:
		return AuthorizationDecision{Allowed: false, DenialCode: "ROLE_NOT_AUTHORIZED", ResolvedRole: actor.Role}, nil
	}
	if scope == domain.SimulationScopeGroup {
		if actor.Role != domain.RoleGameMaster {
			return AuthorizationDecision{Allowed: false, DenialCode: "PLAYER_GROUP_SIMULATION_FORBIDDEN", ResolvedRole: actor.Role}, nil
		}
		if groupID == nil || groupID.IsNil() {
			return AuthorizationDecision{Allowed: false, DenialCode: "GROUP_ID_REQUIRED", ResolvedRole: actor.Role}, nil
		}
	}
	return AuthorizationDecision{Allowed: true, ResolvedRole: actor.Role}, nil
}

// userAdminGroupClient adapts [useradminv1.GroupServiceClient] to [GroupPolicyClient].
type userAdminGroupClient struct {
	client useradminv1.GroupServiceClient
}

// NewUserAdminGroupClient constructs a [GroupPolicyClient] backed by user-admin.
func NewUserAdminGroupClient(client useradminv1.GroupServiceClient) (GroupPolicyClient, error) {
	if client == nil {
		return nil, fmt.Errorf("%w: user-admin GroupServiceClient is nil", domain.ErrInvalidArgument)
	}
	return &userAdminGroupClient{client: client}, nil
}

// GetGroupSimulationPolicy retrieves and parses GROUP.simulation_config guardrails
// for groupID via user-admin.GroupService.GetGroup.
func (c *userAdminGroupClient) GetGroupSimulationPolicy(ctx context.Context, actor domain.Actor, groupID uuid.UUID) (GroupSimulationPolicy, error) {
	if c == nil || c.client == nil {
		return GroupSimulationPolicy{}, fmt.Errorf("%w: group policy client is not initialized", domain.ErrFailedPrecondition)
	}
	resp, err := c.client.GetGroup(ctx, &useradminv1.GetGroupRequest{
		Actor:   actorToProto(actor),
		GroupId: toProtoUUID(groupID),
	})
	if err != nil {
		return GroupSimulationPolicy{}, mapUpstreamGRPCError("get group simulation policy via user-admin", err)
	}

	policy := defaultGroupSimulationPolicy()
	simStruct := resp.GetGroup().GetSimulationConfig()
	if simStruct == nil {
		return policy, nil
	}
	rawJSON, err := json.Marshal(simStruct.AsMap())
	if err != nil {
		return policy, fmt.Errorf("marshal group simulation_config: %w", err)
	}
	var wire struct {
		WeightAdjustment *struct {
			MinBMI          float64 `json:"min_bmi"`
			MaxBMI          float64 `json:"max_bmi"`
			MaxDeltaKg      float64 `json:"max_delta_kg"`
			MaxDeltaPct     float64 `json:"max_delta_pct"`
			CooldownSimDays int     `json:"cooldown_sim_days"`
		} `json:"weight_adjustment"`
		HealthAdjustment *struct {
			MaxTierShiftPerAdjustment int `json:"max_tier_shift_per_adjustment"`
			CooldownSimDays           int `json:"cooldown_sim_days"`
		} `json:"health_adjustment"`
		NPCOwnershipClaim *struct {
			Enabled                bool     `json:"enabled"`
			RequireGMApproval      bool     `json:"require_gm_approval"`
			AllowSameGroupGMNPC    bool     `json:"allow_same_group_gm_npc"`
			MinPlayableAgeYears    int      `json:"min_playable_age_years"`
			MaxPlayableAgeYears    int      `json:"max_playable_age_years"`
			AllowedCreationSources []string `json:"allowed_creation_sources"`
		} `json:"npc_ownership_claim"`
	}
	if err := json.Unmarshal(rawJSON, &wire); err != nil {
		return policy, fmt.Errorf("decode group simulation_config: %w", err)
	}

	if wire.WeightAdjustment != nil {
		if wire.WeightAdjustment.MinBMI > 0 {
			policy.Weight.MinBMI = wire.WeightAdjustment.MinBMI
		}
		if wire.WeightAdjustment.MaxBMI > 0 {
			policy.Weight.MaxBMI = wire.WeightAdjustment.MaxBMI
		}
		if wire.WeightAdjustment.MaxDeltaKg > 0 {
			policy.Weight.MaxDeltaKg = wire.WeightAdjustment.MaxDeltaKg
		}
		if wire.WeightAdjustment.MaxDeltaPct > 0 {
			policy.Weight.MaxDeltaPct = wire.WeightAdjustment.MaxDeltaPct
		}
		policy.Weight.CooldownSimDays = wire.WeightAdjustment.CooldownSimDays
	}
	if wire.HealthAdjustment != nil {
		if wire.HealthAdjustment.MaxTierShiftPerAdjustment > 0 {
			policy.Health.MaxTierShiftPerAdjustment = wire.HealthAdjustment.MaxTierShiftPerAdjustment
		}
		policy.Health.CooldownSimDays = wire.HealthAdjustment.CooldownSimDays
	}
	if wire.NPCOwnershipClaim != nil {
		policy.NPCOwnershipClaim.Enabled = wire.NPCOwnershipClaim.Enabled
		policy.NPCOwnershipClaim.RequiresGMApproval = wire.NPCOwnershipClaim.RequireGMApproval
		policy.NPCOwnershipClaim.AllowSameGroupGMNPC = wire.NPCOwnershipClaim.AllowSameGroupGMNPC
		if wire.NPCOwnershipClaim.MinPlayableAgeYears > 0 {
			policy.NPCOwnershipClaim.MinPlayableAgeYears = wire.NPCOwnershipClaim.MinPlayableAgeYears
		}
		if wire.NPCOwnershipClaim.MaxPlayableAgeYears > 0 {
			policy.NPCOwnershipClaim.MaxPlayableAgeYears = wire.NPCOwnershipClaim.MaxPlayableAgeYears
		}
		if len(wire.NPCOwnershipClaim.AllowedCreationSources) > 0 {
			srcs := make([]domain.CreationSource, 0, len(wire.NPCOwnershipClaim.AllowedCreationSources))
			for _, raw := range wire.NPCOwnershipClaim.AllowedCreationSources {
				srcs = append(srcs, domain.CreationSource(raw))
			}
			policy.NPCOwnershipClaim.AllowedCreationSources = srcs
		}
	}
	return policy, nil
}

// DefaultGroupPolicyClient returns platform-default Group simulation policy
// when USER_ADMIN_GRPC_TARGET is unconfigured in local development or unit tests.
type DefaultGroupPolicyClient struct{}

// GetGroupSimulationPolicy returns platform defaults.
func (DefaultGroupPolicyClient) GetGroupSimulationPolicy(_ context.Context, _ domain.Actor, _ uuid.UUID) (GroupSimulationPolicy, error) {
	return defaultGroupSimulationPolicy(), nil
}

// ResolveOwnerLobbyGroups enumerates LOBBY Groups where ownerActor currently holds
// charID in group_memberships.selected_character_id via user-admin.GroupService.
func (c *userAdminGroupClient) ResolveOwnerLobbyGroups(ctx context.Context, ownerActor domain.Actor, charID uuid.UUID) ([]uuid.UUID, error) {
	if c == nil || c.client == nil {
		return nil, fmt.Errorf("%w: group client is not initialized", domain.ErrFailedPrecondition)
	}
	var (
		matched []uuid.UUID
		cursor  string
	)
	for {
		resp, err := c.client.ListUserGroups(ctx, &useradminv1.ListUserGroupsRequest{
			Actor:        actorToProto(ownerActor),
			StatusFilter: useradminv1.GroupStatus_GROUP_STATUS_LOBBY,
			Page:         &commonv1.PageRequest{Cursor: cursor, PageSize: 50},
		})
		if err != nil {
			return nil, mapUpstreamGRPCError("list owner LOBBY groups via user-admin", err)
		}
		for _, grp := range resp.GetGroups() {
			gid, parseErr := uuid.ParseNonNil(grp.GetGroupId().GetValue())
			if parseErr != nil {
				continue
			}
			hasSeat, seatErr := c.memberHoldsCharacterSeat(ctx, ownerActor, gid, charID)
			if seatErr != nil {
				return nil, seatErr
			}
			if hasSeat {
				matched = append(matched, gid)
			}
		}
		page := resp.GetPageInfo()
		if page == nil || !page.GetHasMore() || page.GetNextCursor() == "" {
			break
		}
		cursor = page.GetNextCursor()
	}
	return matched, nil
}

func (c *userAdminGroupClient) memberHoldsCharacterSeat(
	ctx context.Context,
	ownerActor domain.Actor,
	groupID, charID uuid.UUID,
) (bool, error) {
	var cursor string
	for {
		resp, err := c.client.ListGroupMembers(ctx, &useradminv1.ListGroupMembersRequest{
			Actor:   actorToProto(ownerActor),
			GroupId: toProtoUUID(groupID),
			Page:    &commonv1.PageRequest{Cursor: cursor, PageSize: 100},
		})
		if err != nil {
			return false, mapUpstreamGRPCError("list LOBBY group members via user-admin", err)
		}
		for _, m := range resp.GetMembers() {
			if m.GetUserId().GetValue() == ownerActor.UserID.String() && m.GetSelectedCharacterId().GetValue() == charID.String() {
				return true, nil
			}
		}
		page := resp.GetPageInfo()
		if page == nil || !page.GetHasMore() || page.GetNextCursor() == "" {
			break
		}
		cursor = page.GetNextCursor()
	}
	return false, nil
}

// TransferGroupCharacterSeat synchronizes Group seat hand-offs or GM reversals
// atomically via user-admin.GroupService.TransferGroupCharacterSeat.
func (c *userAdminGroupClient) TransferGroupCharacterSeat(
	ctx context.Context,
	actor domain.Actor,
	groupID, charID, fromUserID, toUserID, transferID uuid.UUID,
	isReversal bool,
) ([]byte, error) {
	if c == nil || c.client == nil {
		return nil, fmt.Errorf("%w: group client is not initialized", domain.ErrFailedPrecondition)
	}
	resp, err := c.client.TransferGroupCharacterSeat(ctx, &useradminv1.TransferGroupCharacterSeatRequest{
		GroupId:       toProtoUUID(groupID),
		CharacterId:   toProtoUUID(charID),
		FromUserId:    toProtoUUID(fromUserID),
		ToUserId:      toProtoUUID(toUserID),
		TransferId:    toProtoUUID(transferID),
		IsReversal:    isReversal,
		CorrelationId: toProtoUUID(actor.CorrelationID.UUID()),
		Actor:         actorToProto(actor),
	})
	if err != nil {
		return nil, mapUpstreamGRPCError("transfer group character seat via user-admin", err)
	}
	if len(resp.GetUpdatedMemberships()) == 0 {
		return nil, nil
	}
	return repository.MarshalSeatSnapshotJSON(groupID, charID, fromUserID, toUserID, transferID, isReversal, time.Now().UTC())
}

// FailClosedGroupSeatClient rejects IN_GROUP seat coordination when
// USER_ADMIN_GRPC_TARGET is unconfigured in server startup.
type FailClosedGroupSeatClient struct{}

// ResolveOwnerLobbyGroups fails closed with ErrFailedPrecondition.
func (FailClosedGroupSeatClient) ResolveOwnerLobbyGroups(_ context.Context, _ domain.Actor, _ uuid.UUID) ([]uuid.UUID, error) {
	return nil, fmt.Errorf("%w: USER_ADMIN_GRPC_TARGET is not configured", domain.ErrFailedPrecondition)
}

// TransferGroupCharacterSeat fails closed with ErrFailedPrecondition.
func (FailClosedGroupSeatClient) TransferGroupCharacterSeat(_ context.Context, _ domain.Actor, _, _, _, _, _ uuid.UUID, _ bool) ([]byte, error) {
	return nil, fmt.Errorf("%w: USER_ADMIN_GRPC_TARGET is not configured", domain.ErrFailedPrecondition)
}

type localNoopGroupSeatClient struct{}

func (localNoopGroupSeatClient) ResolveOwnerLobbyGroups(_ context.Context, _ domain.Actor, _ uuid.UUID) ([]uuid.UUID, error) {
	return nil, nil
}

func (localNoopGroupSeatClient) TransferGroupCharacterSeat(_ context.Context, _ domain.Actor, groupID, charID, fromUserID, toUserID, transferID uuid.UUID, isReversal bool) ([]byte, error) {
	return repository.MarshalSeatSnapshotJSON(groupID, charID, fromUserID, toUserID, transferID, isReversal, time.Now().UTC())
}

type chatServiceBlockChecker struct {
	client chatv1.ChatServiceClient
}

// NewChatServiceBlockChecker constructs a synchronous [ChatBlockChecker] backed by chat-service.
func NewChatServiceBlockChecker(client chatv1.ChatServiceClient) (ChatBlockChecker, error) {
	if client == nil {
		return nil, fmt.Errorf("%w: chat-service ChatServiceClient is nil", domain.ErrInvalidArgument)
	}
	return &chatServiceBlockChecker{client: client}, nil
}

// CheckUsersBlocked calls chat-service.ChatService.CheckUsersBlocked synchronously.
func (c *chatServiceBlockChecker) CheckUsersBlocked(
	ctx context.Context,
	userAID, userBID uuid.UUID,
	correlationID uuid.CorrelationID,
) (bool, error) {
	if c == nil || c.client == nil {
		return false, fmt.Errorf("%w: chat block checker is not initialized", domain.ErrFailedPrecondition)
	}
	corrUUID := correlationID.UUID()
	if corrUUID.IsNil() {
		fresh, err := uuid.NewV7()
		if err != nil {
			return false, fmt.Errorf("generate correlation_id for CheckUsersBlocked: %w", err)
		}
		corrUUID = fresh
	}
	resp, err := c.client.CheckUsersBlocked(ctx, &chatv1.CheckUsersBlockedRequest{
		UserAId:       toProtoUUID(userAID),
		UserBId:       toProtoUUID(userBID),
		CorrelationId: toProtoUUID(corrUUID),
	})
	if err != nil {
		return false, mapUpstreamGRPCError("check chat.user_blocks via chat-service", err)
	}
	return resp.GetBlocked(), nil
}

// FailClosedChatBlockChecker rejects REQUEST transfer block checks when
// CHAT_SERVICE_GRPC_TARGET is unconfigured in server startup.
type FailClosedChatBlockChecker struct{}

// CheckUsersBlocked fails closed with ErrFailedPrecondition.
func (FailClosedChatBlockChecker) CheckUsersBlocked(_ context.Context, _, _ uuid.UUID, _ uuid.CorrelationID) (bool, error) {
	return false, fmt.Errorf("%w: CHAT_SERVICE_GRPC_TARGET is not configured", domain.ErrFailedPrecondition)
}

type localAllowChatBlockChecker struct{}

func (localAllowChatBlockChecker) CheckUsersBlocked(_ context.Context, _, _ uuid.UUID, _ uuid.CorrelationID) (bool, error) {
	return false, nil
}

// userAdminGdprAckClient adapts [useradminv1.GdprServiceClient] to [GdprAckClient].
type userAdminGdprAckClient struct {
	client useradminv1.GdprServiceClient
}

// NewUserAdminGdprAckClient constructs a [GdprAckClient] backed by user-admin.
func NewUserAdminGdprAckClient(client useradminv1.GdprServiceClient) (GdprAckClient, error) {
	if client == nil {
		return nil, fmt.Errorf("%w: user-admin GdprServiceClient is nil", domain.ErrInvalidArgument)
	}
	return &userAdminGdprAckClient{client: client}, nil
}

// RecordErasureAck submits a GDPR Art. 19 acknowledgment to user-admin.
func (c *userAdminGdprAckClient) RecordErasureAck(
	ctx context.Context,
	requestID, userID uuid.UUID,
	serviceVersion string,
	correlationID uuid.CorrelationID,
) error {
	if c == nil || c.client == nil {
		return fmt.Errorf("%w: gdpr ack client is not initialized", domain.ErrFailedPrecondition)
	}
	_, err := c.client.RecordRecipientErasureAck(ctx, &useradminv1.RecordRecipientErasureAckRequest{
		CorrelationId:           toProtoUUID(correlationID.UUID()),
		RecipientService:        serviceProducerName,
		RecipientServiceVersion: serviceVersion,
		RequestId:               toProtoUUID(requestID),
		Status:                  useradminv1.GdprRecipientAckStatus_GDPR_RECIPIENT_ACK_STATUS_ACKNOWLEDGED,
		UserId:                  toProtoUUID(userID),
	})
	if err != nil {
		return fmt.Errorf("record gdpr recipient erasure ack: %w", err)
	}
	return nil
}

// UnconfiguredGdprAckClient fails closed with ErrFailedPrecondition when
// USER_ADMIN_GRPC_TARGET is absent so JetStream retries cleanly once configured.
type UnconfiguredGdprAckClient struct{}

// RecordErasureAck returns ErrFailedPrecondition.
func (UnconfiguredGdprAckClient) RecordErasureAck(_ context.Context, _, _ uuid.UUID, _ string, _ uuid.CorrelationID) error {
	return fmt.Errorf("%w: USER_ADMIN_GRPC_TARGET is not configured for GDPR Art. 19 acknowledgments", domain.ErrFailedPrecondition)
}

func mapUpstreamGRPCError(op string, err error) error {
	if err == nil {
		return nil
	}
	switch status.Code(err) {
	case codes.InvalidArgument:
		return fmt.Errorf("%w: %s: %w", domain.ErrInvalidArgument, op, err)
	case codes.Unauthenticated:
		return fmt.Errorf("%w: %s: %w", domain.ErrUnauthenticated, op, err)
	case codes.PermissionDenied:
		return fmt.Errorf("%w: %s: %w", domain.ErrPermissionDenied, op, err)
	case codes.NotFound:
		return fmt.Errorf("%w: %s: %w", domain.ErrNotFound, op, err)
	case codes.AlreadyExists:
		return fmt.Errorf("%w: %s: %w", domain.ErrConflict, op, err)
	case codes.FailedPrecondition:
		return fmt.Errorf("%w: %s: %w", domain.ErrFailedPrecondition, op, err)
	default:
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
			return fmt.Errorf("%s: %w", op, err)
		}
		return fmt.Errorf("%s: %w", op, err)
	}
}

func actorToProto(actor domain.Actor) *commonv1.ActorContext {
	pb := &commonv1.ActorContext{
		UserId:        toProtoUUID(actor.UserID),
		Role:          roleToProto(actor.Role),
		MfaVerified:   actor.MFAVerified,
		CorrelationId: toProtoUUID(actor.CorrelationID.UUID()),
	}
	return pb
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
