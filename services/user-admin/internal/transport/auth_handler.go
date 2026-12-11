// SPDX-License-Identifier: BSD-3-Clause

package transport

import (
	"context"
	"fmt"
	"strings"

	"google.golang.org/protobuf/types/known/timestamppb"

	commonv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/common/v1"
	useradminv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/useradmin/v1"
	"github.com/ladrost/princesspink/services/user-admin/internal/domain"
	"github.com/ladrost/princesspink/services/user-admin/internal/service"
)

// authHandler adapts [*service.AuthService] to the generated
// [useradminv1.AuthServiceServer] gRPC interface (ADR-0005, ADR-0010, ADR-0018,
// ADR-0025).
type authHandler struct {
	useradminv1.UnimplementedAuthServiceServer
	svc *service.AuthService
}

var _ useradminv1.AuthServiceServer = (*authHandler)(nil)

// NewAuthHandler constructs a [useradminv1.AuthServiceServer] delegating to svc.
func NewAuthHandler(svc *service.AuthService) (useradminv1.AuthServiceServer, error) {
	if svc == nil {
		return nil, fmt.Errorf("%w: AuthService must not be nil", domain.ErrInvalidArgument)
	}
	return &authHandler{svc: svc}, nil
}

// Register implements [useradminv1.AuthServiceServer]. Any RegistrationRole
// outside {PLAYER, SCIENTIST} (including tampered wire enum values) is routed
// to [service.AuthService.Register] so REGISTRATION_PRIVILEGE_REJECTED is
// recorded before returning InvalidArgument/PermissionDenied (ADR-0010).
func (h *authHandler) Register(ctx context.Context, req *useradminv1.RegisterRequest) (*useradminv1.RegisterResponse, error) {
	corrID, err := requireCorrelationFromRequest(ctx, req)
	if err != nil {
		return nil, err
	}

	var (
		role         domain.Role
		roleTampered bool
	)
	switch req.GetRegistrationRole() {
	case useradminv1.RegistrationRole_REGISTRATION_ROLE_PLAYER:
		role = domain.RolePlayer
	case useradminv1.RegistrationRole_REGISTRATION_ROLE_SCIENTIST:
		role = domain.RoleScientist
	case useradminv1.RegistrationRole_REGISTRATION_ROLE_UNSPECIFIED:
		role = ""
	default:
		roleTampered = true
	}

	optConsents := make([]service.OptionalConsentSelection, 0, len(req.GetOptionalConsents()))
	for _, c := range req.GetOptionalConsents() {
		purpose, convErr := consentPurposeFromProto(c.GetPurpose())
		if convErr != nil {
			return nil, ToGRPCError(convErr)
		}
		optConsents = append(optConsents, service.OptionalConsentSelection{
			Purpose: purpose,
			Granted: c.GetGranted(),
		})
	}

	out, err := h.svc.Register(ctx, service.RegisterInput{
		Email:                      req.GetEmail(),
		Password:                   req.GetPassword(),
		DisplayName:                req.GetDisplayName(),
		Role:                       role,
		RoleTampered:               roleTampered,
		PrivacyPolicyVersion:       req.GetPrivacyPolicyVersion(),
		PrivacyPolicyContentSHA384: req.GetPrivacyPolicyContentSha384(),
		AgeThresholdAttested:       req.GetAgeThresholdAttested(),
		OptionalConsents:           optConsents,
		CorrelationID:              corrID,
	})
	if err != nil {
		return nil, ToGRPCError(err)
	}

	return &useradminv1.RegisterResponse{
		User:                      userProfileToProto(out.User),
		EmailVerificationRequired: out.EmailVerificationRequired,
		ServiceVersion:            out.ServiceVersion,
	}, nil
}

// VerifyEmail implements [useradminv1.AuthServiceServer].
func (h *authHandler) VerifyEmail(ctx context.Context, req *useradminv1.VerifyEmailRequest) (*useradminv1.VerifyEmailResponse, error) {
	corrID, err := requireCorrelationFromRequest(ctx, req)
	if err != nil {
		return nil, err
	}

	out, err := h.svc.VerifyEmail(ctx, service.VerifyEmailInput{
		VerificationToken: req.GetVerificationToken(),
		CorrelationID:     corrID,
	})
	if err != nil {
		return nil, ToGRPCError(err)
	}

	return &useradminv1.VerifyEmailResponse{
		UserId:         &commonv1.Uuid{Value: out.UserID.String()},
		Status:         AccountStatusToProto(out.Status),
		ServiceVersion: out.ServiceVersion,
	}, nil
}

// Login implements [useradminv1.AuthServiceServer].
func (h *authHandler) Login(ctx context.Context, req *useradminv1.LoginRequest) (*useradminv1.LoginResponse, error) {
	corrID, err := requireCorrelationFromRequest(ctx, req)
	if err != nil {
		return nil, err
	}

	out, err := h.svc.Login(ctx, service.LoginInput{
		Email:         req.GetEmail(),
		Password:      req.GetPassword(),
		UserAgentHash: req.GetUserAgentHash(),
		IPPrefix:      req.GetIpPrefix(),
		CorrelationID: corrID,
	})
	if err != nil {
		return nil, ToGRPCError(err)
	}

	methods := make([]useradminv1.MfaMethod, 0, len(out.AvailableMFAMethods))
	for _, m := range out.AvailableMFAMethods {
		methods = append(methods, mfaMethodToProto(m))
	}

	resp := &useradminv1.LoginResponse{
		User:                  userProfileToProto(out.User),
		MfaRequired:           out.MFARequired,
		MfaChallengeToken:     out.MFAChallengeToken,
		AvailableMfaMethods:   methods,
		PostLoginRedirectPath: out.PostLoginRedirectPath,
		ServiceVersion:        out.ServiceVersion,
	}
	if out.Tokens != nil {
		resp.Tokens = authTokensToProto(*out.Tokens)
	}
	return resp, nil
}

// BeginWebAuthnAssertion implements [useradminv1.AuthServiceServer].
func (h *authHandler) BeginWebAuthnAssertion(ctx context.Context, req *useradminv1.BeginWebAuthnAssertionRequest) (*useradminv1.BeginWebAuthnAssertionResponse, error) {
	actorPtr, corrID, err := parseOptionalActorAndCorrelation(ctx, req)
	if err != nil {
		return nil, err
	}

	out, err := h.svc.BeginWebAuthnAssertion(ctx, service.BeginWebAuthnAssertionInput{
		MFAChallengeToken: req.GetMfaChallengeToken(),
		Actor:             actorPtr,
		CorrelationID:     corrID,
	})
	if err != nil {
		return nil, ToGRPCError(err)
	}

	return &useradminv1.BeginWebAuthnAssertionResponse{
		OptionsJson:    out.OptionsJSON,
		ExpiresAt:      timestamppb.New(out.ExpiresAt.UTC()),
		ServiceVersion: out.ServiceVersion,
	}, nil
}

// VerifyMfa implements [useradminv1.AuthServiceServer].
func (h *authHandler) VerifyMfa(ctx context.Context, req *useradminv1.VerifyMfaRequest) (*useradminv1.VerifyMfaResponse, error) {
	actorPtr, corrID, err := parseOptionalActorAndCorrelation(ctx, req)
	if err != nil {
		return nil, err
	}

	var method domain.MFAMethod
	if !req.GetUseRecoveryCode() {
		var mErr error
		method, mErr = mfaMethodFromProto(req.GetMethod())
		if mErr != nil {
			return nil, ToGRPCError(mErr)
		}
	}

	out, err := h.svc.VerifyMFA(ctx, service.VerifyMFAInput{
		MFAChallengeToken:     req.GetMfaChallengeToken(),
		Actor:                 actorPtr,
		Method:                method,
		TOTPCode:              req.GetTotpCode(),
		UseRecoveryCode:       req.GetUseRecoveryCode(),
		WebAuthnAssertionJSON: req.GetWebauthnAssertionJson(),
		CorrelationID:         corrID,
	})
	if err != nil {
		return nil, ToGRPCError(err)
	}

	return &useradminv1.VerifyMfaResponse{
		User:                  userProfileToProto(out.User),
		Tokens:                authTokensToProto(out.Tokens),
		MfaVerifiedAt:         timestamppb.New(out.MFAVerifiedAt.UTC()),
		PostLoginRedirectPath: out.PostLoginRedirectPath,
		ServiceVersion:        out.ServiceVersion,
	}, nil
}

// RefreshSession implements [useradminv1.AuthServiceServer].
func (h *authHandler) RefreshSession(ctx context.Context, req *useradminv1.RefreshSessionRequest) (*useradminv1.RefreshSessionResponse, error) {
	corrID, err := requireCorrelationFromRequest(ctx, req)
	if err != nil {
		return nil, err
	}

	out, err := h.svc.RefreshSession(ctx, service.RefreshSessionInput{
		RefreshToken:  req.GetRefreshToken(),
		UserAgentHash: req.GetUserAgentHash(),
		IPPrefix:      req.GetIpPrefix(),
		CorrelationID: corrID,
	})
	if err != nil {
		return nil, ToGRPCError(err)
	}

	return &useradminv1.RefreshSessionResponse{
		User:           userProfileToProto(out.User),
		Tokens:         authTokensToProto(out.Tokens),
		ServiceVersion: out.ServiceVersion,
	}, nil
}

// Logout implements [useradminv1.AuthServiceServer].
func (h *authHandler) Logout(ctx context.Context, req *useradminv1.LogoutRequest) (*useradminv1.LogoutResponse, error) {
	actor, err := requireActorFromRequest(ctx, req)
	if err != nil {
		return nil, err
	}

	out, err := h.svc.Logout(ctx, service.LogoutInput{
		Actor:        actor,
		RefreshToken: req.GetRefreshToken(),
	})
	if err != nil {
		return nil, ToGRPCError(err)
	}

	return &useradminv1.LogoutResponse{
		RevokedAt:      timestamppb.New(out.RevokedAt.UTC()),
		ServiceVersion: out.ServiceVersion,
	}, nil
}

// RevokeAllSessions implements [useradminv1.AuthServiceServer].
func (h *authHandler) RevokeAllSessions(ctx context.Context, req *useradminv1.RevokeAllSessionsRequest) (*useradminv1.RevokeAllSessionsResponse, error) {
	actor, err := requireActorFromRequest(ctx, req)
	if err != nil {
		return nil, err
	}

	out, err := h.svc.RevokeAllSessions(ctx, service.RevokeAllSessionsInput{
		Actor: actor,
	})
	if err != nil {
		return nil, ToGRPCError(err)
	}

	return &useradminv1.RevokeAllSessionsResponse{
		RevokedSessionCount: out.RevokedSessionCount,
		ServiceVersion:      out.ServiceVersion,
	}, nil
}

// ChangePassword implements [useradminv1.AuthServiceServer].
func (h *authHandler) ChangePassword(ctx context.Context, req *useradminv1.ChangePasswordRequest) (*useradminv1.ChangePasswordResponse, error) {
	actor, err := requireActorFromRequest(ctx, req)
	if err != nil {
		return nil, err
	}

	out, err := h.svc.ChangePassword(ctx, service.ChangePasswordInput{
		Actor:           actor,
		CurrentPassword: req.GetCurrentPassword(),
		NewPassword:     req.GetNewPassword(),
	})
	if err != nil {
		return nil, ToGRPCError(err)
	}

	return &useradminv1.ChangePasswordResponse{
		MustChangePassword:    out.MustChangePassword,
		MfaEnrollmentRequired: out.MFAEnrollmentRequired,
		ServiceVersion:        out.ServiceVersion,
	}, nil
}

// RequestPasswordReset implements [useradminv1.AuthServiceServer].
func (h *authHandler) RequestPasswordReset(ctx context.Context, req *useradminv1.RequestPasswordResetRequest) (*useradminv1.RequestPasswordResetResponse, error) {
	corrID, err := requireCorrelationFromRequest(ctx, req)
	if err != nil {
		return nil, err
	}

	out, err := h.svc.RequestPasswordReset(ctx, service.RequestPasswordResetInput{
		Email:         req.GetEmail(),
		CorrelationID: corrID,
	})
	if err != nil {
		return nil, ToGRPCError(err)
	}

	return &useradminv1.RequestPasswordResetResponse{
		Accepted:       out.Accepted,
		ServiceVersion: out.ServiceVersion,
	}, nil
}

// CompletePasswordReset implements [useradminv1.AuthServiceServer].
func (h *authHandler) CompletePasswordReset(ctx context.Context, req *useradminv1.CompletePasswordResetRequest) (*useradminv1.CompletePasswordResetResponse, error) {
	corrID, err := requireCorrelationFromRequest(ctx, req)
	if err != nil {
		return nil, err
	}

	out, err := h.svc.CompletePasswordReset(ctx, service.CompletePasswordResetInput{
		ResetToken:    strings.TrimSpace(req.GetResetToken()),
		NewPassword:   req.GetNewPassword(),
		CorrelationID: corrID,
	})
	if err != nil {
		return nil, ToGRPCError(err)
	}

	return &useradminv1.CompletePasswordResetResponse{
		CompletedAt:    timestamppb.New(out.CompletedAt.UTC()),
		ServiceVersion: out.ServiceVersion,
	}, nil
}

// GetJwks implements [useradminv1.AuthServiceServer].
func (h *authHandler) GetJwks(ctx context.Context, _ *useradminv1.GetJwksRequest) (*useradminv1.GetJwksResponse, error) {
	out, err := h.svc.GetJWKS(ctx)
	if err != nil {
		return nil, ToGRPCError(err)
	}
	return &useradminv1.GetJwksResponse{
		Keys:           out.Keys,
		ServiceVersion: out.ServiceVersion,
	}, nil
}
