// SPDX-License-Identifier: BSD-3-Clause

package transport

import (
	"context"
	"fmt"
	"math"
	"strings"
	"time"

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
		UserID:                  uid,
		Role:                    roleFromProto(pb.GetRole()),
		SessionID:               sessionID,
		MFAVerified:             pb.GetMfaVerified(),
		BootstrapOnboardingOnly: pb.GetBootstrapOnboardingOnly(),
		CorrelationID:           corrID,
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

type targetUserRequest interface {
	actorRequest
	GetTargetUserId() *commonv1.Uuid
}

type exportRequestIDRequest interface {
	actorRequest
	GetRequestId() *commonv1.Uuid
}

func parseActorWithOptionalTargetUser[T interface {
	comparable
	targetUserRequest
}](ctx context.Context, req T) (service.Actor, *uuid.UserID, error) {
	actor, err := requireActorFromRequest(ctx, req)
	if err != nil {
		return service.Actor{}, nil, err
	}
	var targetID *uuid.UserID
	if rawTarget := strings.TrimSpace(req.GetTargetUserId().GetValue()); rawTarget != "" {
		parsed, parseErr := uuid.ParseUserID(rawTarget)
		if parseErr != nil {
			return service.Actor{}, nil, ToGRPCError(fmt.Errorf("%w: invalid target_user_id", domain.ErrInvalidArgument))
		}
		targetID = &parsed
	}
	return actor, targetID, nil
}

func parseActorWithRequiredRequestID[T interface {
	comparable
	exportRequestIDRequest
}](ctx context.Context, req T) (service.Actor, uuid.UUID, error) {
	actor, err := requireActorFromRequest(ctx, req)
	if err != nil {
		return service.Actor{}, uuid.Nil, err
	}
	reqID, err := uuid.ParseNonNil(strings.TrimSpace(req.GetRequestId().GetValue()))
	if err != nil {
		return service.Actor{}, uuid.Nil, ToGRPCError(fmt.Errorf("%w: invalid request_id", domain.ErrInvalidArgument))
	}
	return actor, reqID, nil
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
		Year:  int32(min(max(d.Year, math.MinInt32), math.MaxInt32)),
		Month: int32(min(max(d.Month, math.MinInt32), math.MaxInt32)),
		Day:   int32(min(max(d.Day, math.MinInt32), math.MaxInt32)),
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

// consentPurposeToProto converts a domain [domain.ConsentPurpose] to its wire
// [useradminv1.ConsentPurpose] enum.
func consentPurposeToProto(purpose domain.ConsentPurpose) useradminv1.ConsentPurpose {
	switch purpose {
	case domain.ConsentPurposePrivacyNoticeAcknowledged:
		return useradminv1.ConsentPurpose_CONSENT_PURPOSE_PRIVACY_NOTICE_ACKNOWLEDGED
	case domain.ConsentPurposeAgeThresholdAttested:
		return useradminv1.ConsentPurpose_CONSENT_PURPOSE_AGE_THRESHOLD_ATTESTED
	case domain.ConsentPurposeOptionalCommunityDisplay:
		return useradminv1.ConsentPurpose_CONSENT_PURPOSE_OPTIONAL_COMMUNITY_DISPLAY
	case domain.ConsentPurposeOptionalProductCommunications:
		return useradminv1.ConsentPurpose_CONSENT_PURPOSE_OPTIONAL_PRODUCT_COMMUNICATIONS
	default:
		return useradminv1.ConsentPurpose_CONSENT_PURPOSE_UNSPECIFIED
	}
}

// consentSourceToProto converts a domain [domain.ConsentSource] to its wire
// [useradminv1.ConsentSource] enum.
func consentSourceToProto(source domain.ConsentSource) useradminv1.ConsentSource {
	switch source {
	case domain.ConsentSourceSignUp:
		return useradminv1.ConsentSource_CONSENT_SOURCE_SIGN_UP
	case domain.ConsentSourceAccountPrivacyUI:
		return useradminv1.ConsentSource_CONSENT_SOURCE_ACCOUNT_PRIVACY_UI
	case domain.ConsentSourceAPI:
		return useradminv1.ConsentSource_CONSENT_SOURCE_API
	case domain.ConsentSourceAdminRecorded:
		return useradminv1.ConsentSource_CONSENT_SOURCE_ADMIN_RECORDED
	default:
		return useradminv1.ConsentSource_CONSENT_SOURCE_UNSPECIFIED
	}
}

// consentSourceFromProto converts an optional wire [useradminv1.ConsentSource]
// enum into a domain [domain.ConsentSource] pointer (nil when unspecified).
func consentSourceFromProto(source useradminv1.ConsentSource) (*domain.ConsentSource, error) {
	switch source {
	case useradminv1.ConsentSource_CONSENT_SOURCE_UNSPECIFIED:
		return nil, nil
	case useradminv1.ConsentSource_CONSENT_SOURCE_SIGN_UP:
		s := domain.ConsentSourceSignUp
		return &s, nil
	case useradminv1.ConsentSource_CONSENT_SOURCE_ACCOUNT_PRIVACY_UI:
		s := domain.ConsentSourceAccountPrivacyUI
		return &s, nil
	case useradminv1.ConsentSource_CONSENT_SOURCE_API:
		s := domain.ConsentSourceAPI
		return &s, nil
	case useradminv1.ConsentSource_CONSENT_SOURCE_ADMIN_RECORDED:
		s := domain.ConsentSourceAdminRecorded
		return &s, nil
	default:
		return nil, fmt.Errorf("%w: unsupported consent source %v", domain.ErrInvalidArgument, source)
	}
}

// consentRecordToProto serializes a [domain.UserConsent] into its wire
// [useradminv1.ConsentRecord] message.
func consentRecordToProto(c domain.UserConsent) *useradminv1.ConsentRecord {
	return &useradminv1.ConsentRecord{
		ConsentId:           &commonv1.Uuid{Value: c.ID.String()},
		UserId:              &commonv1.Uuid{Value: c.UserID.String()},
		Purpose:             consentPurposeToProto(c.Purpose),
		Granted:             c.Granted,
		PolicyVersion:       c.PolicyVersion,
		PolicyContentSha384: c.PolicyContentSHA384,
		Source:              consentSourceToProto(c.Source),
		RecordedAt:          timestamppb.New(c.RecordedAt.UTC()),
	}
}

// consentRecordsToProto converts a slice of [domain.UserConsent] records to wire messages.
func consentRecordsToProto(items []domain.UserConsent) []*useradminv1.ConsentRecord {
	out := make([]*useradminv1.ConsentRecord, 0, len(items))
	for _, c := range items {
		out = append(out, consentRecordToProto(c))
	}
	return out
}

func gdprRequestTypeToProto(t domain.GdprRequestType) useradminv1.GdprRequestType {
	switch t {
	case domain.GdprRequestTypeAccessExport:
		return useradminv1.GdprRequestType_GDPR_REQUEST_TYPE_ACCESS_EXPORT
	case domain.GdprRequestTypeRectification:
		return useradminv1.GdprRequestType_GDPR_REQUEST_TYPE_RECTIFICATION
	case domain.GdprRequestTypeErasure:
		return useradminv1.GdprRequestType_GDPR_REQUEST_TYPE_ERASURE
	case domain.GdprRequestTypeRestriction:
		return useradminv1.GdprRequestType_GDPR_REQUEST_TYPE_RESTRICTION
	case domain.GdprRequestTypeObjection:
		return useradminv1.GdprRequestType_GDPR_REQUEST_TYPE_OBJECTION
	default:
		return useradminv1.GdprRequestType_GDPR_REQUEST_TYPE_UNSPECIFIED
	}
}

func gdprRequestStatusToProto(s domain.GdprRequestStatus) useradminv1.GdprRequestStatus {
	switch s {
	case domain.GdprRequestStatusPending:
		return useradminv1.GdprRequestStatus_GDPR_REQUEST_STATUS_PENDING
	case domain.GdprRequestStatusInProgress:
		return useradminv1.GdprRequestStatus_GDPR_REQUEST_STATUS_IN_PROGRESS
	case domain.GdprRequestStatusGracePeriod:
		return useradminv1.GdprRequestStatus_GDPR_REQUEST_STATUS_GRACE_PERIOD
	case domain.GdprRequestStatusCompleted:
		return useradminv1.GdprRequestStatus_GDPR_REQUEST_STATUS_COMPLETED
	case domain.GdprRequestStatusRejected:
		return useradminv1.GdprRequestStatus_GDPR_REQUEST_STATUS_REJECTED
	case domain.GdprRequestStatusCancelled:
		return useradminv1.GdprRequestStatus_GDPR_REQUEST_STATUS_CANCELLED //nolint:misspell // Generated Protobuf enum identifier matches schema literal.
	case domain.GdprRequestStatusPartiallyRetainedLegalHold:
		return useradminv1.GdprRequestStatus_GDPR_REQUEST_STATUS_PARTIALLY_RETAINED_LEGAL_HOLD
	default:
		return useradminv1.GdprRequestStatus_GDPR_REQUEST_STATUS_UNSPECIFIED
	}
}

func legalHoldBasisToProto(b *domain.LegalHoldBasis) useradminv1.LegalHoldBasis {
	if b == nil {
		return useradminv1.LegalHoldBasis_LEGAL_HOLD_BASIS_UNSPECIFIED
	}
	switch *b {
	case domain.LegalHoldBasisArt173BLegalObligation:
		return useradminv1.LegalHoldBasis_LEGAL_HOLD_BASIS_ART_17_3_B_LEGAL_OBLIGATION
	case domain.LegalHoldBasisArt173EAbusePrevention:
		return useradminv1.LegalHoldBasis_LEGAL_HOLD_BASIS_ART_17_3_E_ABUSE_PREVENTION
	case domain.LegalHoldBasisArt173ELegalClaims:
		return useradminv1.LegalHoldBasis_LEGAL_HOLD_BASIS_ART_17_3_E_LEGAL_CLAIMS
	default:
		return useradminv1.LegalHoldBasis_LEGAL_HOLD_BASIS_UNSPECIFIED
	}
}

func gdprRecipientAckStatusToProto(s domain.GdprRecipientAckStatus) useradminv1.GdprRecipientAckStatus {
	switch s {
	case domain.GdprRecipientAckStatusPending:
		return useradminv1.GdprRecipientAckStatus_GDPR_RECIPIENT_ACK_STATUS_PENDING
	case domain.GdprRecipientAckStatusAcknowledged:
		return useradminv1.GdprRecipientAckStatus_GDPR_RECIPIENT_ACK_STATUS_ACKNOWLEDGED
	case domain.GdprRecipientAckStatusFailed:
		return useradminv1.GdprRecipientAckStatus_GDPR_RECIPIENT_ACK_STATUS_FAILED
	default:
		return useradminv1.GdprRecipientAckStatus_GDPR_RECIPIENT_ACK_STATUS_UNSPECIFIED
	}
}

func gdprRequestToProto(req domain.GdprRequest) *useradminv1.GdprRequest {
	acks := make([]*useradminv1.GdprRecipientAcknowledgment, 0, len(req.RecipientAcknowledgments))
	for _, ack := range req.RecipientAcknowledgments {
		pbAck := &useradminv1.GdprRecipientAcknowledgment{
			RecipientService: ack.RecipientService,
			Status:           gdprRecipientAckStatusToProto(ack.Status),
			ServiceVersion:   ack.ServiceVersion,
			UpdatedAt:        timestamppb.New(ack.UpdatedAt.UTC()),
		}
		if ack.AcknowledgedAt != nil {
			pbAck.AcknowledgedAt = timestamppb.New(ack.AcknowledgedAt.UTC())
		}
		acks = append(acks, pbAck)
	}

	out := &useradminv1.GdprRequest{
		RequestId:                &commonv1.Uuid{Value: req.ID.String()},
		UserId:                   &commonv1.Uuid{Value: req.UserID.String()},
		RequestType:              gdprRequestTypeToProto(req.Type),
		Status:                   gdprRequestStatusToProto(req.Status),
		GroundsCode:              req.GroundsCode,
		UserStatement:            req.UserStatement,
		ResolutionReason:         req.ResolutionReason,
		LegalHoldBasis:           legalHoldBasisToProto(req.LegalHoldBasis),
		RequestedByActorId:       &commonv1.Uuid{Value: req.RequestedByActorID.String()},
		RequestedAt:              timestamppb.New(req.RequestedAt.UTC()),
		DueAt:                    timestamppb.New(req.DueAt.UTC()),
		UpdatedAt:                timestamppb.New(req.UpdatedAt.UTC()),
		RecipientAcknowledgments: acks,
	}
	if req.ResolvedByAdminID != nil {
		out.ResolvedByAdminId = &commonv1.Uuid{Value: req.ResolvedByAdminID.String()}
	}
	if req.ExtendedDueAt != nil {
		out.ExtendedDueAt = timestamppb.New(req.ExtendedDueAt.UTC())
	}
	if req.ExecuteAfter != nil {
		out.ExecuteAfter = timestamppb.New(req.ExecuteAfter.UTC())
	}
	if req.CompletedAt != nil {
		out.CompletedAt = timestamppb.New(req.CompletedAt.UTC())
	}
	return out
}

func dataExportStatusToProto(req domain.GdprRequest, art *domain.GdprExportArtifact, now time.Time) *useradminv1.DataExportStatus {
	out := &useradminv1.DataExportStatus{
		RequestId: &commonv1.Uuid{Value: req.ID.String()},
		UserId:    &commonv1.Uuid{Value: req.UserID.String()},
		Status:    gdprRequestStatusToProto(req.Status),
	}
	if art == nil {
		return out
	}

	out.ArtifactId = &commonv1.Uuid{Value: art.ID.String()}
	out.ExportFormat = art.ExportFormat
	out.ExportSchemaVersion = art.ExportSchemaVersion
	out.IncludedContexts = append([]string(nil), art.IncludedContexts...)
	out.PayloadSha384 = art.PayloadSHA384
	out.PayloadSizeBytes = art.PayloadSizeBytes
	out.GeneratedAt = timestamppb.New(art.GeneratedAt.UTC())
	out.ExpiresAt = timestamppb.New(art.ExpiresAt.UTC())
	if art.DownloadedAt != nil {
		out.DownloadedAt = timestamppb.New(art.DownloadedAt.UTC())
	}
	if art.PurgedAt != nil {
		out.PurgedAt = timestamppb.New(art.PurgedAt.UTC())
	}
	out.DownloadAvailable = req.Status == domain.GdprRequestStatusCompleted &&
		art.PurgedAt == nil &&
		!now.IsZero() &&
		art.ExpiresAt.After(now.UTC())
	return out
}

func optionalGdprRequestTypeFromProto(t useradminv1.GdprRequestType) (*domain.GdprRequestType, error) {
	switch t {
	case useradminv1.GdprRequestType_GDPR_REQUEST_TYPE_UNSPECIFIED:
		return nil, nil
	case useradminv1.GdprRequestType_GDPR_REQUEST_TYPE_ACCESS_EXPORT:
		v := domain.GdprRequestTypeAccessExport
		return &v, nil
	case useradminv1.GdprRequestType_GDPR_REQUEST_TYPE_RECTIFICATION:
		v := domain.GdprRequestTypeRectification
		return &v, nil
	case useradminv1.GdprRequestType_GDPR_REQUEST_TYPE_ERASURE:
		v := domain.GdprRequestTypeErasure
		return &v, nil
	case useradminv1.GdprRequestType_GDPR_REQUEST_TYPE_RESTRICTION:
		v := domain.GdprRequestTypeRestriction
		return &v, nil
	case useradminv1.GdprRequestType_GDPR_REQUEST_TYPE_OBJECTION:
		v := domain.GdprRequestTypeObjection
		return &v, nil
	default:
		return nil, fmt.Errorf("%w: unsupported gdpr request_type %v", domain.ErrInvalidArgument, t)
	}
}

func optionalGdprRequestStatusFromProto(s useradminv1.GdprRequestStatus) (*domain.GdprRequestStatus, error) {
	switch s {
	case useradminv1.GdprRequestStatus_GDPR_REQUEST_STATUS_UNSPECIFIED:
		return nil, nil
	case useradminv1.GdprRequestStatus_GDPR_REQUEST_STATUS_PENDING:
		v := domain.GdprRequestStatusPending
		return &v, nil
	case useradminv1.GdprRequestStatus_GDPR_REQUEST_STATUS_IN_PROGRESS:
		v := domain.GdprRequestStatusInProgress
		return &v, nil
	case useradminv1.GdprRequestStatus_GDPR_REQUEST_STATUS_GRACE_PERIOD:
		v := domain.GdprRequestStatusGracePeriod
		return &v, nil
	case useradminv1.GdprRequestStatus_GDPR_REQUEST_STATUS_COMPLETED:
		v := domain.GdprRequestStatusCompleted
		return &v, nil
	case useradminv1.GdprRequestStatus_GDPR_REQUEST_STATUS_REJECTED:
		v := domain.GdprRequestStatusRejected
		return &v, nil
	case useradminv1.GdprRequestStatus_GDPR_REQUEST_STATUS_CANCELLED: //nolint:misspell // Generated Protobuf enum identifier matches schema literal.
		v := domain.GdprRequestStatusCancelled
		return &v, nil
	case useradminv1.GdprRequestStatus_GDPR_REQUEST_STATUS_PARTIALLY_RETAINED_LEGAL_HOLD:
		v := domain.GdprRequestStatusPartiallyRetainedLegalHold
		return &v, nil
	default:
		return nil, fmt.Errorf("%w: unsupported gdpr request status %v", domain.ErrInvalidArgument, s)
	}
}

func optionalLegalHoldBasisFromProto(b useradminv1.LegalHoldBasis) (*domain.LegalHoldBasis, error) {
	switch b {
	case useradminv1.LegalHoldBasis_LEGAL_HOLD_BASIS_UNSPECIFIED:
		return nil, nil
	case useradminv1.LegalHoldBasis_LEGAL_HOLD_BASIS_ART_17_3_B_LEGAL_OBLIGATION:
		v := domain.LegalHoldBasisArt173BLegalObligation
		return &v, nil
	case useradminv1.LegalHoldBasis_LEGAL_HOLD_BASIS_ART_17_3_E_ABUSE_PREVENTION:
		v := domain.LegalHoldBasisArt173EAbusePrevention
		return &v, nil
	case useradminv1.LegalHoldBasis_LEGAL_HOLD_BASIS_ART_17_3_E_LEGAL_CLAIMS:
		v := domain.LegalHoldBasisArt173ELegalClaims
		return &v, nil
	default:
		return nil, fmt.Errorf("%w: unsupported legal_hold_basis %v", domain.ErrInvalidArgument, b)
	}
}

func gdprRecipientAckStatusFromProto(s useradminv1.GdprRecipientAckStatus) (domain.GdprRecipientAckStatus, error) {
	switch s {
	case useradminv1.GdprRecipientAckStatus_GDPR_RECIPIENT_ACK_STATUS_PENDING:
		return domain.GdprRecipientAckStatusPending, nil
	case useradminv1.GdprRecipientAckStatus_GDPR_RECIPIENT_ACK_STATUS_ACKNOWLEDGED:
		return domain.GdprRecipientAckStatusAcknowledged, nil
	case useradminv1.GdprRecipientAckStatus_GDPR_RECIPIENT_ACK_STATUS_FAILED:
		return domain.GdprRecipientAckStatusFailed, nil
	default:
		return "", fmt.Errorf("%w: unsupported recipient acknowledgment status %v", domain.ErrInvalidArgument, s)
	}
}

func processingRestrictionGroundFromProto(g useradminv1.ProcessingRestrictionGround) (domain.ProcessingRestrictionGround, error) {
	switch g {
	case useradminv1.ProcessingRestrictionGround_PROCESSING_RESTRICTION_GROUND_ACCURACY_CONTESTED:
		return domain.ProcessingRestrictionGroundAccuracyContested, nil
	case useradminv1.ProcessingRestrictionGround_PROCESSING_RESTRICTION_GROUND_UNLAWFUL_PROCESSING_OPPOSED_ERASURE:
		return domain.ProcessingRestrictionGroundUnlawfulProcessingOpposedErasure, nil
	case useradminv1.ProcessingRestrictionGround_PROCESSING_RESTRICTION_GROUND_LEGAL_CLAIMS_RETENTION:
		return domain.ProcessingRestrictionGroundLegalClaimsRetention, nil
	case useradminv1.ProcessingRestrictionGround_PROCESSING_RESTRICTION_GROUND_PENDING_OBJECTION_VERIFICATION:
		return domain.ProcessingRestrictionGroundPendingObjectionVerification, nil
	default:
		return "", fmt.Errorf("%w: unsupported processing restriction ground %v", domain.ErrInvalidArgument, g)
	}
}

func objectionScopeFromProto(o useradminv1.ObjectionScope) (domain.ObjectionScope, error) {
	switch o {
	case useradminv1.ObjectionScope_OBJECTION_SCOPE_SESSION_SECURITY_METADATA:
		return domain.ObjectionScopeSessionSecurityMetadata, nil
	case useradminv1.ObjectionScope_OBJECTION_SCOPE_COMMUNITY_ALMANAC_ATTRIBUTION:
		return domain.ObjectionScopeCommunityAlmanacAttribution, nil
	case useradminv1.ObjectionScope_OBJECTION_SCOPE_GOVERNANCE_AUDIT_INTEREST:
		return domain.ObjectionScopeGovernanceAuditInterest, nil
	default:
		return "", fmt.Errorf("%w: unsupported objection scope %v", domain.ErrInvalidArgument, o)
	}
}

func parseGdprPageRequest(page *commonv1.PageRequest) (int32, *uuid.UUID, error) {
	if page == nil {
		return 0, nil, nil
	}
	var cursor *uuid.UUID
	if raw := strings.TrimSpace(page.GetCursor()); raw != "" {
		parsed, err := uuid.ParseNonNil(raw)
		if err != nil {
			return 0, nil, fmt.Errorf("%w: invalid pagination cursor", domain.ErrInvalidArgument)
		}
		cursor = &parsed
	}
	return page.GetPageSize(), cursor, nil
}

func authorizationActionFromProto(a useradminv1.AuthorizationAction) (domain.AuthorizationAction, error) {
	switch a {
	case useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_WEBSITE_READ_CUSTOM_PAGE:
		return domain.AuthActionWebsiteReadCustomPage, nil
	case useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_WEBSITE_ADMIN_MUTATE:
		return domain.AuthActionWebsiteAdminMutate, nil
	case useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_PORTAL_VIEW_WORLDS:
		return domain.AuthActionPortalViewWorlds, nil
	case useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_PORTAL_VIEW_STATISTICS:
		return domain.AuthActionPortalViewStatistics, nil
	case useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_PORTAL_VIEW_ALMANACS:
		return domain.AuthActionPortalViewAlmanacs, nil
	case useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_PORTAL_VIEW_STATUS:
		return domain.AuthActionPortalViewStatus, nil
	case useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_STATS_READ_OBSERVATORY:
		return domain.AuthActionStatsReadObservatory, nil
	case useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_STATS_EXPORT_AGGREGATE:
		return domain.AuthActionStatsExportAggregate, nil
	case useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_SHEET_READ_CHARACTER:
		return domain.AuthActionSheetReadCharacter, nil
	case useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_LINEAGE_READ_OWNED:
		return domain.AuthActionLineageReadOwned, nil
	case useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_LINEAGE_READ_GROUP:
		return domain.AuthActionLineageReadGroup, nil
	case useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_CHARACTER_TRANSFER_MUTATE:
		return domain.AuthActionCharacterTransferMutate, nil
	case useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_CHARACTER_TRANSFER_REVERT:
		return domain.AuthActionCharacterTransferRevert, nil
	case useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_PROGRESSION_ACCESS:
		return domain.AuthActionProgressionAccess, nil
	case useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_GM_CAMPAIGN_MANAGE:
		return domain.AuthActionGMCampaignManage, nil
	case useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_CHAT_PARTICIPATE:
		return domain.AuthActionChatParticipate, nil
	case useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_CHAT_MODERATE_GROUP:
		return domain.AuthActionChatModerateGroup, nil
	case useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_SYSADMIN_EXECUTE_ACTION:
		return domain.AuthActionSysAdminExecuteAction, nil
	case useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_SYSADMIN_EXECUTE_HIGH_IMPACT:
		return domain.AuthActionSysAdminExecuteHighImpact, nil
	case useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_SHEET_MUTATE:
		return domain.AuthActionSheetMutate, nil
	case useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_ECO_STATUS_VIEW:
		return domain.AuthActionEcoStatusView, nil
	case useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_GM_PROMOTION_MANAGE:
		return domain.AuthActionGMPromotionManage, nil
	case useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_ADMIN_USERS_MANAGE:
		return domain.AuthActionAdminUsersManage, nil
	case useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_GDPR_SELF_SERVICE:
		return domain.AuthActionGdprSelfService, nil
	case useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_GDPR_ADMIN_MANAGE:
		return domain.AuthActionGdprAdminManage, nil
	case useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_STATS_CHANGE_REQUEST_SUBMIT:
		return domain.AuthActionStatsChangeRequestSubmit, nil
	case useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_STATS_CHANGE_REQUEST_REVIEW:
		return domain.AuthActionStatsChangeRequestReview, nil
	case useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_UNSPECIFIED:
		return "", fmt.Errorf("%w: authorization action must be specified", domain.ErrInvalidArgument)
	default:
		return "", fmt.Errorf("%w: unrecognized authorization action %v", domain.ErrInvalidArgument, a)
	}
}

func simulationScopeFromProto(s commonv1.SimulationScope) (domain.SimulationScope, error) {
	switch s {
	case commonv1.SimulationScope_SIMULATION_SCOPE_GROUP:
		return domain.SimulationScopeGroup, nil
	case commonv1.SimulationScope_SIMULATION_SCOPE_PLAYER_STANDALONE:
		return domain.SimulationScopePlayerStandalone, nil
	case commonv1.SimulationScope_SIMULATION_SCOPE_UNSPECIFIED:
		return "", fmt.Errorf("%w: simulation scope must be specified", domain.ErrInvalidArgument)
	default:
		return "", fmt.Errorf("%w: unrecognized simulation scope %v", domain.ErrInvalidArgument, s)
	}
}

func optionalGroupStatusToProto(s domain.GroupStatus) useradminv1.GroupStatus {
	if s == "" {
		return useradminv1.GroupStatus_GROUP_STATUS_UNSPECIFIED
	}
	return groupStatusToProto(s)
}
