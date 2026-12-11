// SPDX-License-Identifier: BSD-3-Clause

package transport

import (
	"context"
	"fmt"
	"strings"

	"google.golang.org/protobuf/types/known/structpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	commonv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/common/v1"
	useradminv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/useradmin/v1"
	"github.com/ladrost/princesspink/libs/proto/grpcutil"
	"github.com/ladrost/princesspink/libs/uuid"
	"github.com/ladrost/princesspink/services/user-admin/internal/domain"
	"github.com/ladrost/princesspink/services/user-admin/internal/service"
)

// sessionScopeToProto maps a domain [domain.SessionScope] to its wire
// [useradminv1.SessionScope] enum.
func sessionScopeToProto(scope domain.SessionScope) useradminv1.SessionScope {
	switch scope {
	case domain.SessionScopeFull:
		return useradminv1.SessionScope_SESSION_SCOPE_FULL
	case domain.SessionScopeBootstrapOnboardingOnly:
		return useradminv1.SessionScope_SESSION_SCOPE_BOOTSTRAP_ONBOARDING_ONLY
	case domain.SessionScopePrivacyOnly:
		return useradminv1.SessionScope_SESSION_SCOPE_PRIVACY_ONLY
	default:
		return useradminv1.SessionScope_SESSION_SCOPE_UNSPECIFIED
	}
}

// mfaMethodToProto maps a domain [domain.MFAMethod] to its wire
// [useradminv1.MfaMethod] enum.
func mfaMethodToProto(method domain.MFAMethod) useradminv1.MfaMethod {
	switch method {
	case domain.MFAMethodTOTP:
		return useradminv1.MfaMethod_MFA_METHOD_TOTP
	case domain.MFAMethodWebAuthn:
		return useradminv1.MfaMethod_MFA_METHOD_WEBAUTHN
	default:
		return useradminv1.MfaMethod_MFA_METHOD_UNSPECIFIED
	}
}

// mfaMethodFromProto maps a wire [useradminv1.MfaMethod] enum into a domain
// [domain.MFAMethod].
func mfaMethodFromProto(method useradminv1.MfaMethod) (domain.MFAMethod, error) {
	switch method {
	case useradminv1.MfaMethod_MFA_METHOD_TOTP:
		return domain.MFAMethodTOTP, nil
	case useradminv1.MfaMethod_MFA_METHOD_WEBAUTHN:
		return domain.MFAMethodWebAuthn, nil
	default:
		return "", fmt.Errorf("%w: unsupported mfa_method %v", domain.ErrInvalidArgument, method)
	}
}

// consentPurposeFromProto converts a wire [useradminv1.ConsentPurpose] enum to
// a domain [domain.ConsentPurpose].
func consentPurposeFromProto(purpose useradminv1.ConsentPurpose) (domain.ConsentPurpose, error) {
	switch purpose {
	case useradminv1.ConsentPurpose_CONSENT_PURPOSE_PRIVACY_NOTICE_ACKNOWLEDGED:
		return domain.ConsentPurposePrivacyNoticeAcknowledged, nil
	case useradminv1.ConsentPurpose_CONSENT_PURPOSE_AGE_THRESHOLD_ATTESTED:
		return domain.ConsentPurposeAgeThresholdAttested, nil
	case useradminv1.ConsentPurpose_CONSENT_PURPOSE_OPTIONAL_COMMUNITY_DISPLAY:
		return domain.ConsentPurposeOptionalCommunityDisplay, nil
	case useradminv1.ConsentPurpose_CONSENT_PURPOSE_OPTIONAL_PRODUCT_COMMUNICATIONS:
		return domain.ConsentPurposeOptionalProductCommunications, nil
	default:
		return "", fmt.Errorf("%w: unsupported consent purpose %v", domain.ErrInvalidArgument, purpose)
	}
}

// roleFromProto converts a wire [commonv1.Role] enum to a domain [domain.Role].
func roleFromProto(role commonv1.Role) domain.Role {
	switch role {
	case commonv1.Role_ROLE_PLAYER:
		return domain.RolePlayer
	case commonv1.Role_ROLE_GAME_MASTER:
		return domain.RoleGameMaster
	case commonv1.Role_ROLE_SYSTEM_ADMIN:
		return domain.RoleSystemAdmin
	case commonv1.Role_ROLE_SCIENTIST:
		return domain.RoleScientist
	default:
		return ""
	}
}

// userProfileToProto serializes a sanitized [domain.User] into its wire
// [useradminv1.UserProfile] message (never carrying password hashes or MFA secrets).
func userProfileToProto(u domain.User) *useradminv1.UserProfile {
	out := &useradminv1.UserProfile{
		UserId:             &commonv1.Uuid{Value: u.ID.String()},
		Email:              u.Email,
		DisplayName:        u.DisplayName,
		Role:               RoleToProto(u.Role),
		Status:             AccountStatusToProto(u.Status),
		MfaEnabled:         u.MFAEnabled,
		MustChangePassword: u.MustChangePassword,
		CreatedAt:          timestamppb.New(u.CreatedAt.UTC()),
		UpdatedAt:          timestamppb.New(u.UpdatedAt.UTC()),
	}
	if u.EmailVerifiedAt != nil {
		out.EmailVerifiedAt = timestamppb.New(u.EmailVerifiedAt.UTC())
	}
	return out
}

// authTokensToProto serializes [service.AuthTokens] into its wire
// [useradminv1.AuthTokens] representation.
func authTokensToProto(t service.AuthTokens) *useradminv1.AuthTokens {
	return &useradminv1.AuthTokens{
		AccessToken:           t.AccessToken,
		AccessTokenExpiresAt:  timestamppb.New(t.AccessTokenExpiresAt.UTC()),
		RefreshToken:          t.RefreshToken,
		RefreshTokenExpiresAt: timestamppb.New(t.RefreshTokenExpiresAt.UTC()),
		SessionId:             &commonv1.Uuid{Value: t.SessionID.String()},
		SessionScope:          sessionScopeToProto(t.Scope),
	}
}

// actorFromProto parses and validates a required [commonv1.ActorContext] into a
// [service.Actor], inheriting correlation_id from gRPC metadata when omitted.
func actorFromProto(ctx context.Context, pb *commonv1.ActorContext) (service.Actor, error) {
	if pb == nil {
		return service.Actor{}, fmt.Errorf("%w: actor context is required", domain.ErrUnauthenticated)
	}
	uid, err := uuid.ParseUserID(strings.TrimSpace(pb.GetUserId().GetValue()))
	if err != nil {
		return service.Actor{}, fmt.Errorf("%w: invalid actor user_id", domain.ErrInvalidArgument)
	}

	var sessionID uuid.UUID
	if rawSess := strings.TrimSpace(pb.GetSessionId().GetValue()); rawSess != "" {
		parsedSess, sessErr := uuid.ParseNonNil(rawSess)
		if sessErr != nil {
			return service.Actor{}, fmt.Errorf("%w: invalid actor session_id", domain.ErrInvalidArgument)
		}
		sessionID = parsedSess
	}

	corrID, err := optionalCorrelationIDFromProto(ctx, pb.GetCorrelationId())
	if err != nil {
		return service.Actor{}, err
	}

	actor := service.Actor{
		UserID:        uid,
		Role:          roleFromProto(pb.GetRole()),
		SessionID:     sessionID,
		MFAVerified:   pb.GetMfaVerified(),
		CorrelationID: corrID,
	}
	if ts := pb.GetMfaVerifiedAt(); ts != nil {
		t := ts.AsTime().UTC()
		actor.MFAVerifiedAt = &t
	}
	return actor, nil
}

// optionalCorrelationIDFromProto parses an optional Protobuf correlation UUIDv7,
// falling back to incoming gRPC metadata via [grpcutil.CorrelationIDFromContext].
func optionalCorrelationIDFromProto(ctx context.Context, pb *commonv1.Uuid) (uuid.CorrelationID, error) {
	if raw := strings.TrimSpace(pb.GetValue()); raw != "" {
		parsed, err := uuid.ParseCorrelationID(raw)
		if err != nil {
			return uuid.CorrelationID{}, fmt.Errorf("%w: invalid correlation_id", domain.ErrInvalidArgument)
		}
		return parsed, nil
	}
	if corrID, ok := grpcutil.CorrelationIDFromContext(ctx); ok {
		return corrID, nil
	}
	return uuid.CorrelationID{}, nil
}

type actorRequest interface {
	GetActor() *commonv1.ActorContext
}

type correlationRequest interface {
	GetCorrelationId() *commonv1.Uuid
}

func requireActorFromRequest[T interface {
	comparable
	actorRequest
}](ctx context.Context, req T) (service.Actor, error) {
	var zero T
	if req == zero {
		return service.Actor{}, ToGRPCError(fmt.Errorf("%w: request must not be nil", domain.ErrInvalidArgument))
	}
	actor, err := actorFromProto(ctx, req.GetActor())
	if err != nil {
		return service.Actor{}, ToGRPCError(err)
	}
	return actor, nil
}

func requireCorrelationFromRequest[T interface {
	comparable
	correlationRequest
}](ctx context.Context, req T) (uuid.CorrelationID, error) {
	var zero T
	if req == zero {
		return uuid.CorrelationID{}, ToGRPCError(fmt.Errorf("%w: request must not be nil", domain.ErrInvalidArgument))
	}
	corrID, err := optionalCorrelationIDFromProto(ctx, req.GetCorrelationId())
	if err != nil {
		return uuid.CorrelationID{}, ToGRPCError(err)
	}
	return corrID, nil
}

func parseOptionalActorAndCorrelation[T interface {
	comparable
	actorRequest
	correlationRequest
}](ctx context.Context, req T) (*service.Actor, uuid.CorrelationID, error) {
	corrID, err := requireCorrelationFromRequest(ctx, req)
	if err != nil {
		return nil, uuid.CorrelationID{}, err
	}
	if req.GetActor() == nil {
		return nil, corrID, nil
	}
	actor, err := actorFromProto(ctx, req.GetActor())
	if err != nil {
		return nil, uuid.CorrelationID{}, ToGRPCError(err)
	}
	return &actor, corrID, nil
}

// groupStatusToProto converts a [domain.GroupStatus] to its Protobuf enum.
func groupStatusToProto(s domain.GroupStatus) useradminv1.GroupStatus {
	switch s {
	case domain.GroupStatusLobby:
		return useradminv1.GroupStatus_GROUP_STATUS_LOBBY
	case domain.GroupStatusActive:
		return useradminv1.GroupStatus_GROUP_STATUS_ACTIVE
	case domain.GroupStatusPausedNoGM:
		return useradminv1.GroupStatus_GROUP_STATUS_PAUSED_NO_GM
	case domain.GroupStatusArchived:
		return useradminv1.GroupStatus_GROUP_STATUS_ARCHIVED
	default:
		return useradminv1.GroupStatus_GROUP_STATUS_UNSPECIFIED
	}
}

// groupStatusFromProto converts a Protobuf [useradminv1.GroupStatus] to a
// [domain.GroupStatus].
func groupStatusFromProto(s useradminv1.GroupStatus) (domain.GroupStatus, error) {
	switch s {
	case useradminv1.GroupStatus_GROUP_STATUS_LOBBY:
		return domain.GroupStatusLobby, nil
	case useradminv1.GroupStatus_GROUP_STATUS_ACTIVE:
		return domain.GroupStatusActive, nil
	case useradminv1.GroupStatus_GROUP_STATUS_PAUSED_NO_GM:
		return domain.GroupStatusPausedNoGM, nil
	case useradminv1.GroupStatus_GROUP_STATUS_ARCHIVED:
		return domain.GroupStatusArchived, nil
	case useradminv1.GroupStatus_GROUP_STATUS_UNSPECIFIED:
		return "", fmt.Errorf("%w: group status must be specified", domain.ErrInvalidArgument)
	default:
		return "", fmt.Errorf("%w: unrecognized group status %v", domain.ErrInvalidArgument, s)
	}
}

// groupMemberRoleToProto converts a [domain.GroupMemberRole] to its Protobuf enum.
func groupMemberRoleToProto(r domain.GroupMemberRole) useradminv1.GroupMemberRole {
	switch r {
	case domain.GroupMemberRolePlayer:
		return useradminv1.GroupMemberRole_GROUP_MEMBER_ROLE_PLAYER
	case domain.GroupMemberRoleGameMaster:
		return useradminv1.GroupMemberRole_GROUP_MEMBER_ROLE_GAME_MASTER
	default:
		return useradminv1.GroupMemberRole_GROUP_MEMBER_ROLE_UNSPECIFIED
	}
}

// invitationStatusToProto converts a [domain.InvitationStatus] to its Protobuf enum.
func invitationStatusToProto(s domain.InvitationStatus) useradminv1.InvitationStatus {
	switch s {
	case domain.InvitationStatusPending:
		return useradminv1.InvitationStatus_INVITATION_STATUS_PENDING
	case domain.InvitationStatusAccepted:
		return useradminv1.InvitationStatus_INVITATION_STATUS_ACCEPTED
	case domain.InvitationStatusDeclined:
		return useradminv1.InvitationStatus_INVITATION_STATUS_DECLINED
	case domain.InvitationStatusExpired:
		return useradminv1.InvitationStatus_INVITATION_STATUS_EXPIRED
	case domain.InvitationStatusRevoked:
		return useradminv1.InvitationStatus_INVITATION_STATUS_REVOKED
	default:
		return useradminv1.InvitationStatus_INVITATION_STATUS_UNSPECIFIED
	}
}

// simDateToProto converts an optional [domain.SimDate] to [commonv1.SimDate].
func simDateToProto(d *domain.SimDate) *commonv1.SimDate {
	if d == nil {
		return nil
	}
	return &commonv1.SimDate{
		Year:  int32(d.Year),  //nolint:gosec // Domain SimDate.Validate guarantees Year in [1, 9999].
		Month: int32(d.Month), //nolint:gosec // Domain SimDate.Validate guarantees Month in [1, 12].
		Day:   int32(d.Day),   //nolint:gosec // Domain SimDate.Validate guarantees Day in [1, 31].
	}
}

// simDateFromProto converts and validates a [commonv1.SimDate] into [domain.SimDate].
func simDateFromProto(pb *commonv1.SimDate) (*domain.SimDate, error) {
	if pb == nil {
		return nil, nil
	}
	d := domain.SimDate{
		Year:  int(pb.GetYear()),
		Month: int(pb.GetMonth()),
		Day:   int(pb.GetDay()),
	}
	if err := d.Validate(); err != nil {
		return nil, err
	}
	return &d, nil
}

// groupToProto converts a [domain.Group] into its Protobuf representation.
func groupToProto(g domain.Group) (*useradminv1.Group, error) {
	cfgMap, err := g.SimulationConfig.ToMap()
	if err != nil {
		return nil, err
	}
	cfgStruct, err := structpb.NewStruct(cfgMap)
	if err != nil {
		return nil, fmt.Errorf("encode simulation_config struct: %w", err)
	}
	return &useradminv1.Group{
		GroupId:          &commonv1.Uuid{Value: g.ID.String()},
		Name:             g.Name,
		GameMasterId:     &commonv1.Uuid{Value: g.GameMasterID.String()},
		Status:           groupStatusToProto(g.Status),
		SimStartDate:     simDateToProto(g.SimStartDate),
		SimulationConfig: cfgStruct,
		CreatedAt:        timestamppb.New(g.CreatedAt.UTC()),
		UpdatedAt:        timestamppb.New(g.UpdatedAt.UTC()),
	}, nil
}

// groupMemberToProto converts a [domain.GroupMembership] into its Protobuf representation.
func groupMemberToProto(m domain.GroupMembership) *useradminv1.GroupMember {
	out := &useradminv1.GroupMember{
		MembershipId: &commonv1.Uuid{Value: m.ID.String()},
		GroupId:      &commonv1.Uuid{Value: m.GroupID.String()},
		UserId:       &commonv1.Uuid{Value: m.UserID.String()},
		MemberRole:   groupMemberRoleToProto(m.MemberRole),
		JoinedAt:     timestamppb.New(m.JoinedAt.UTC()),
	}
	if m.SelectedCharacterID != nil {
		out.SelectedCharacterId = &commonv1.Uuid{Value: m.SelectedCharacterID.String()}
	}
	if m.SelectionLockedAt != nil {
		out.SelectionLockedAt = timestamppb.New(m.SelectionLockedAt.UTC())
	}
	if m.RemovedAt != nil {
		out.RemovedAt = timestamppb.New(m.RemovedAt.UTC())
	}
	return out
}

// groupInvitationToProto converts a [domain.GroupInvitation] into its Protobuf representation.
func groupInvitationToProto(inv domain.GroupInvitation) *useradminv1.GroupInvitation {
	out := &useradminv1.GroupInvitation{
		InvitationId:    &commonv1.Uuid{Value: inv.ID.String()},
		GroupId:         &commonv1.Uuid{Value: inv.GroupID.String()},
		InvitedByUserId: &commonv1.Uuid{Value: inv.InvitedByUserID.String()},
		Status:          invitationStatusToProto(inv.Status),
		ExpiresAt:       timestamppb.New(inv.ExpiresAt.UTC()),
		CreatedAt:       timestamppb.New(inv.CreatedAt.UTC()),
	}
	if inv.InviteeUserID != nil {
		out.InviteeUserId = &commonv1.Uuid{Value: inv.InviteeUserID.String()}
	}
	return out
}

// gmPromotionStatusToProto converts a [domain.GmPromotionStatus] to its Protobuf enum.
func gmPromotionStatusToProto(s domain.GmPromotionStatus) useradminv1.GmPromotionStatus {
	switch s {
	case domain.GmPromotionStatusPending:
		return useradminv1.GmPromotionStatus_GM_PROMOTION_STATUS_PENDING
	case domain.GmPromotionStatusApproved:
		return useradminv1.GmPromotionStatus_GM_PROMOTION_STATUS_APPROVED
	case domain.GmPromotionStatusRejected:
		return useradminv1.GmPromotionStatus_GM_PROMOTION_STATUS_REJECTED
	case domain.GmPromotionStatusCancelled:
		return useradminv1.GmPromotionStatus_GM_PROMOTION_STATUS_CANCELLED //nolint:misspell // Generated Protobuf enum value from libs/proto/princesspink/useradmin/v1/governance.proto.
	case domain.GmPromotionStatusExpired:
		return useradminv1.GmPromotionStatus_GM_PROMOTION_STATUS_EXPIRED
	default:
		return useradminv1.GmPromotionStatus_GM_PROMOTION_STATUS_UNSPECIFIED
	}
}

// gmPromotionStatusFromProto converts a Protobuf [useradminv1.GmPromotionStatus]
// into a [domain.GmPromotionStatus].
func gmPromotionStatusFromProto(s useradminv1.GmPromotionStatus) (domain.GmPromotionStatus, error) {
	switch s {
	case useradminv1.GmPromotionStatus_GM_PROMOTION_STATUS_PENDING:
		return domain.GmPromotionStatusPending, nil
	case useradminv1.GmPromotionStatus_GM_PROMOTION_STATUS_APPROVED:
		return domain.GmPromotionStatusApproved, nil
	case useradminv1.GmPromotionStatus_GM_PROMOTION_STATUS_REJECTED:
		return domain.GmPromotionStatusRejected, nil
	case useradminv1.GmPromotionStatus_GM_PROMOTION_STATUS_CANCELLED: //nolint:misspell // Generated Protobuf enum value from libs/proto/princesspink/useradmin/v1/governance.proto.
		return domain.GmPromotionStatusCancelled, nil
	case useradminv1.GmPromotionStatus_GM_PROMOTION_STATUS_EXPIRED:
		return domain.GmPromotionStatusExpired, nil
	case useradminv1.GmPromotionStatus_GM_PROMOTION_STATUS_UNSPECIFIED:
		return "", fmt.Errorf("%w: gm promotion status must be specified", domain.ErrInvalidArgument)
	default:
		return "", fmt.Errorf("%w: unrecognized gm promotion status %v", domain.ErrInvalidArgument, s)
	}
}

// gmPromotionRequestToProto serializes a [domain.GmPromotionRequest] into its
// wire [useradminv1.GmPromotionRequestRecord] message.
func gmPromotionRequestToProto(req domain.GmPromotionRequest) *useradminv1.GmPromotionRequestRecord {
	out := &useradminv1.GmPromotionRequestRecord{
		RequestId:       &commonv1.Uuid{Value: req.ID.String()},
		RequesterUserId: &commonv1.Uuid{Value: req.RequesterUserID.String()},
		TargetGmUserId:  &commonv1.Uuid{Value: req.TargetGMUserID.String()},
		Status:          gmPromotionStatusToProto(req.Status),
		RequestNote:     req.RequestNote,
		DecisionReason:  req.DecisionReason,
		ExpiresAt:       timestamppb.New(req.ExpiresAt.UTC()),
		CreatedAt:       timestamppb.New(req.CreatedAt.UTC()),
	}
	if req.DecidedAt != nil {
		out.DecidedAt = timestamppb.New(req.DecidedAt.UTC())
	}
	return out
}

// userBanToProto serializes a [domain.UserBan] into its wire
// [useradminv1.UserBanRecord] message.
func userBanToProto(ban domain.UserBan) *useradminv1.UserBanRecord {
	out := &useradminv1.UserBanRecord{
		BanId:           &commonv1.Uuid{Value: ban.ID.String()},
		UserId:          &commonv1.Uuid{Value: ban.UserID.String()},
		BannedByAdminId: &commonv1.Uuid{Value: ban.BannedByAdminID.String()},
		PriorRole:       RoleToProto(ban.PriorRole),
		Reason:          ban.Reason,
		BannedAt:        timestamppb.New(ban.BannedAt.UTC()),
		LiftReason:      ban.LiftReason,
	}
	if ban.LiftedAt != nil {
		out.LiftedAt = timestamppb.New(ban.LiftedAt.UTC())
	}
	if ban.LiftedByAdminID != nil {
		out.LiftedByAdminId = &commonv1.Uuid{Value: ban.LiftedByAdminID.String()}
	}
	return out
}

// ecoModeProfileFromProto converts a [commonv1.EcoModeProfile] to [domain.EcoModeProfile].
func ecoModeProfileFromProto(p commonv1.EcoModeProfile) (domain.EcoModeProfile, error) {
	switch p {
	case commonv1.EcoModeProfile_ECO_MODE_PROFILE_OFF:
		return domain.EcoModeProfileOff, nil
	case commonv1.EcoModeProfile_ECO_MODE_PROFILE_BALANCED:
		return domain.EcoModeProfileBalanced, nil
	case commonv1.EcoModeProfile_ECO_MODE_PROFILE_DEEP_ECO:
		return domain.EcoModeProfileDeepEco, nil
	case commonv1.EcoModeProfile_ECO_MODE_PROFILE_UNSPECIFIED:
		return "", fmt.Errorf("%w: eco mode profile must be specified", domain.ErrInvalidArgument)
	default:
		return "", fmt.Errorf("%w: unrecognized eco mode profile %v", domain.ErrInvalidArgument, p)
	}
}

// ecoTierFromProto converts a [commonv1.EcoTier] to [domain.EcoTier].
func ecoTierFromProto(t commonv1.EcoTier) (domain.EcoTier, error) {
	switch t {
	case commonv1.EcoTier_ECO_TIER_CORE:
		return domain.EcoTierCore, nil
	case commonv1.EcoTier_ECO_TIER_STATISTICS:
		return domain.EcoTierStatistics, nil
	case commonv1.EcoTier_ECO_TIER_GAMEPLAY_SHEETS:
		return domain.EcoTierGameplaySheets, nil
	case commonv1.EcoTier_ECO_TIER_CHAT:
		return domain.EcoTierChat, nil
	case commonv1.EcoTier_ECO_TIER_SIMULATION_CONTROL:
		return domain.EcoTierSimulationControl, nil
	case commonv1.EcoTier_ECO_TIER_SIMULATION_WORKERS:
		return domain.EcoTierSimulationWorkers, nil
	case commonv1.EcoTier_ECO_TIER_UNSPECIFIED:
		return "", fmt.Errorf("%w: eco tier must be specified", domain.ErrInvalidArgument)
	default:
		return "", fmt.Errorf("%w: unrecognized eco tier %v", domain.ErrInvalidArgument, t)
	}
}

// ecoTierOverrideFromProto converts a wire [useradminv1.EcoTierOverride] into
// a domain [domain.EcoTierOverride].
func ecoTierOverrideFromProto(pb *useradminv1.EcoTierOverride) (domain.EcoTierOverride, error) {
	if pb == nil {
		return domain.EcoTierOverride{}, fmt.Errorf("%w: eco tier override must not be nil", domain.ErrInvalidArgument)
	}
	tier, err := ecoTierFromProto(pb.GetTier())
	if err != nil {
		return domain.EcoTierOverride{}, err
	}
	out := domain.EcoTierOverride{
		Tier:      tier,
		PinReason: pb.GetPinReason(),
	}
	if d := pb.GetIdleCooldown(); d != nil {
		if err := d.CheckValid(); err != nil {
			return domain.EcoTierOverride{}, fmt.Errorf("%w: invalid idle_cooldown", domain.ErrInvalidArgument)
		}
		dur := d.AsDuration()
		out.IdleCooldown = &dur
	}
	if d := pb.GetLogoutCooldown(); d != nil {
		if err := d.CheckValid(); err != nil {
			return domain.EcoTierOverride{}, fmt.Errorf("%w: invalid logout_cooldown", domain.ErrInvalidArgument)
		}
		dur := d.AsDuration()
		out.LogoutCooldown = &dur
	}
	if ts := pb.GetPinAwakeUntil(); ts != nil {
		if err := ts.CheckValid(); err != nil {
			return domain.EcoTierOverride{}, fmt.Errorf("%w: invalid pin_awake_until", domain.ErrInvalidArgument)
		}
		t := ts.AsTime().UTC()
		out.PinAwakeUntil = &t
	}
	return out, nil
}

// ecoModePolicyToProto serializes a [domain.EcoModePolicy] into its wire
// [useradminv1.EcoModePolicy] message.
func ecoModePolicyToProto(p domain.EcoModePolicy) *useradminv1.EcoModePolicy {
	return service.EcoModePolicyToProto(p)
}

// rolePresenceCountToProto serializes a [domain.RolePresenceCount] into its
// wire [useradminv1.RolePresenceCount] message.
func rolePresenceCountToProto(c domain.RolePresenceCount) *useradminv1.RolePresenceCount {
	return &useradminv1.RolePresenceCount{
		Role:                   RoleToProto(c.Role),
		ActiveSessionCount:     c.ActiveSessionCount,
		PrewarmingSessionCount: c.PrewarmingSessionCount,
	}
}
