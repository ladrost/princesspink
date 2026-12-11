// SPDX-License-Identifier: BSD-3-Clause

package transport

import (
	"context"
	"fmt"
	"strings"

	"google.golang.org/protobuf/types/known/timestamppb"

	commonv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/common/v1"
	useradminv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/useradmin/v1"
	"github.com/ladrost/princesspink/libs/proto/grpcutil"
	"github.com/ladrost/princesspink/libs/uuid"
	"github.com/ladrost/princesspink/services/user-admin/internal/domain"
	"github.com/ladrost/princesspink/services/user-admin/internal/service"
)

// SessionScopeToProto maps a domain [domain.SessionScope] to its wire
// [useradminv1.SessionScope] enum.
func SessionScopeToProto(scope domain.SessionScope) useradminv1.SessionScope {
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

// MFAMethodToProto maps a domain [domain.MFAMethod] to its wire
// [useradminv1.MfaMethod] enum.
func MFAMethodToProto(method domain.MFAMethod) useradminv1.MfaMethod {
	switch method {
	case domain.MFAMethodTOTP:
		return useradminv1.MfaMethod_MFA_METHOD_TOTP
	case domain.MFAMethodWebAuthn:
		return useradminv1.MfaMethod_MFA_METHOD_WEBAUTHN
	default:
		return useradminv1.MfaMethod_MFA_METHOD_UNSPECIFIED
	}
}

// MFAMethodFromProto maps a wire [useradminv1.MfaMethod] enum into a domain
// [domain.MFAMethod].
func MFAMethodFromProto(method useradminv1.MfaMethod) (domain.MFAMethod, error) {
	switch method {
	case useradminv1.MfaMethod_MFA_METHOD_TOTP:
		return domain.MFAMethodTOTP, nil
	case useradminv1.MfaMethod_MFA_METHOD_WEBAUTHN:
		return domain.MFAMethodWebAuthn, nil
	default:
		return "", fmt.Errorf("%w: unsupported mfa_method %v", domain.ErrInvalidArgument, method)
	}
}

// ConsentPurposeFromProto converts a wire [useradminv1.ConsentPurpose] enum to
// a domain [domain.ConsentPurpose].
func ConsentPurposeFromProto(purpose useradminv1.ConsentPurpose) (domain.ConsentPurpose, error) {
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

// RoleFromProto converts a wire [commonv1.Role] enum to a domain [domain.Role].
func RoleFromProto(role commonv1.Role) domain.Role {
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

// UserProfileToProto serializes a sanitized [domain.User] into its wire
// [useradminv1.UserProfile] message (never carrying password hashes or MFA secrets).
func UserProfileToProto(u domain.User) *useradminv1.UserProfile {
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

// AuthTokensToProto serializes [service.AuthTokens] into its wire
// [useradminv1.AuthTokens] representation.
func AuthTokensToProto(t service.AuthTokens) *useradminv1.AuthTokens {
	return &useradminv1.AuthTokens{
		AccessToken:           t.AccessToken,
		AccessTokenExpiresAt:  timestamppb.New(t.AccessTokenExpiresAt.UTC()),
		RefreshToken:          t.RefreshToken,
		RefreshTokenExpiresAt: timestamppb.New(t.RefreshTokenExpiresAt.UTC()),
		SessionId:             &commonv1.Uuid{Value: t.SessionID.String()},
		SessionScope:          SessionScopeToProto(t.Scope),
	}
}

// ActorFromProto parses and validates a required [commonv1.ActorContext] into a
// [service.Actor], inheriting correlation_id from gRPC metadata when omitted.
func ActorFromProto(ctx context.Context, pb *commonv1.ActorContext) (service.Actor, error) {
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

	corrID, err := OptionalCorrelationIDFromProto(ctx, pb.GetCorrelationId())
	if err != nil {
		return service.Actor{}, err
	}

	actor := service.Actor{
		UserID:        uid,
		Role:          RoleFromProto(pb.GetRole()),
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

// OptionalCorrelationIDFromProto parses an optional Protobuf correlation UUIDv7,
// falling back to incoming gRPC metadata via [grpcutil.CorrelationIDFromContext].
func OptionalCorrelationIDFromProto(ctx context.Context, pb *commonv1.Uuid) (uuid.CorrelationID, error) {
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
	actor, err := ActorFromProto(ctx, req.GetActor())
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
	corrID, err := OptionalCorrelationIDFromProto(ctx, req.GetCorrelationId())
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
	actor, err := ActorFromProto(ctx, req.GetActor())
	if err != nil {
		return nil, uuid.CorrelationID{}, ToGRPCError(err)
	}
	return &actor, corrID, nil
}
