// SPDX-License-Identifier: BSD-3-Clause

package transport

import (
	"context"
	"fmt"
	"strings"

	"google.golang.org/protobuf/types/known/timestamppb"

	commonv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/common/v1"
	useradminv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/useradmin/v1"
	"github.com/ladrost/princesspink/libs/uuid"
	"github.com/ladrost/princesspink/services/user-admin/internal/domain"
	"github.com/ladrost/princesspink/services/user-admin/internal/service"
)

// userHandler adapts [*service.UserService] to the generated
// [useradminv1.UserServiceServer] gRPC interface. Generic UpdateUserRole RPCs
// are intentionally omitted (ADR-0010). GDPR Art. 16 email-change RPCs
// (RequestEmailChange / ConfirmEmailChange) remain on the embedded
// [useradminv1.UnimplementedUserServiceServer] until P1-23.
type userHandler struct {
	useradminv1.UnimplementedUserServiceServer
	svc *service.UserService
}

var _ useradminv1.UserServiceServer = (*userHandler)(nil)

// NewUserHandler constructs a [useradminv1.UserServiceServer] delegating to svc.
func NewUserHandler(svc *service.UserService) (useradminv1.UserServiceServer, error) {
	if svc == nil {
		return nil, fmt.Errorf("%w: UserService must not be nil", domain.ErrInvalidArgument)
	}
	return &userHandler{svc: svc}, nil
}

// GetUser implements [useradminv1.UserServiceServer].
func (h *userHandler) GetUser(ctx context.Context, req *useradminv1.GetUserRequest) (*useradminv1.GetUserResponse, error) {
	actor, err := requireActorFromRequest(ctx, req)
	if err != nil {
		return nil, err
	}

	var targetID *uuid.UserID
	if rawTarget := strings.TrimSpace(req.GetTargetUserId().GetValue()); rawTarget != "" {
		parsed, parseErr := uuid.ParseUserID(rawTarget)
		if parseErr != nil {
			return nil, ToGRPCError(fmt.Errorf("%w: invalid target_user_id", domain.ErrInvalidArgument))
		}
		targetID = &parsed
	}

	out, err := h.svc.GetUser(ctx, service.GetUserInput{
		Actor:        actor,
		TargetUserID: targetID,
	})
	if err != nil {
		return nil, ToGRPCError(err)
	}

	return &useradminv1.GetUserResponse{
		User:           userProfileToProto(out.User),
		ServiceVersion: out.ServiceVersion,
	}, nil
}

// UpdateProfile implements [useradminv1.UserServiceServer].
func (h *userHandler) UpdateProfile(ctx context.Context, req *useradminv1.UpdateProfileRequest) (*useradminv1.UpdateProfileResponse, error) {
	actor, err := requireActorFromRequest(ctx, req)
	if err != nil {
		return nil, err
	}

	out, err := h.svc.UpdateProfile(ctx, service.UpdateProfileInput{
		Actor:       actor,
		DisplayName: req.GetDisplayName(),
	})
	if err != nil {
		return nil, ToGRPCError(err)
	}

	return &useradminv1.UpdateProfileResponse{
		User:           userProfileToProto(out.User),
		ServiceVersion: out.ServiceVersion,
	}, nil
}

// EnrollTotp implements [useradminv1.UserServiceServer].
func (h *userHandler) EnrollTotp(ctx context.Context, req *useradminv1.EnrollTotpRequest) (*useradminv1.EnrollTotpResponse, error) {
	actor, err := requireActorFromRequest(ctx, req)
	if err != nil {
		return nil, err
	}

	out, err := h.svc.EnrollTOTP(ctx, service.EnrollTOTPInput{
		Actor: actor,
	})
	if err != nil {
		return nil, ToGRPCError(err)
	}

	return &useradminv1.EnrollTotpResponse{
		CredentialId:   &commonv1.Uuid{Value: out.CredentialID.String()},
		OtpauthUri:     out.OTPAuthURI,
		ServiceVersion: out.ServiceVersion,
	}, nil
}

// ConfirmTotp implements [useradminv1.UserServiceServer].
func (h *userHandler) ConfirmTotp(ctx context.Context, req *useradminv1.ConfirmTotpRequest) (*useradminv1.ConfirmTotpResponse, error) {
	actor, err := requireActorFromRequest(ctx, req)
	if err != nil {
		return nil, err
	}
	credID, err := uuid.ParseNonNil(strings.TrimSpace(req.GetCredentialId().GetValue()))
	if err != nil {
		return nil, ToGRPCError(fmt.Errorf("%w: invalid credential_id", domain.ErrInvalidArgument))
	}

	out, err := h.svc.ConfirmTOTP(ctx, service.ConfirmTOTPInput{
		Actor:        actor,
		CredentialID: credID,
		TOTPCode:     req.GetTotpCode(),
	})
	if err != nil {
		return nil, ToGRPCError(err)
	}

	resp := &useradminv1.ConfirmTotpResponse{
		RecoveryCodes:  out.RecoveryCodes,
		ServiceVersion: out.ServiceVersion,
	}
	if out.UpgradedTokens != nil {
		resp.UpgradedTokens = authTokensToProto(*out.UpgradedTokens)
	}
	return resp, nil
}

// BeginWebAuthnRegistration implements [useradminv1.UserServiceServer].
func (h *userHandler) BeginWebAuthnRegistration(ctx context.Context, req *useradminv1.BeginWebAuthnRegistrationRequest) (*useradminv1.BeginWebAuthnRegistrationResponse, error) {
	actor, err := requireActorFromRequest(ctx, req)
	if err != nil {
		return nil, err
	}

	out, err := h.svc.BeginWebAuthnRegistration(ctx, service.BeginWebAuthnRegistrationInput{
		Actor: actor,
	})
	if err != nil {
		return nil, ToGRPCError(err)
	}

	return &useradminv1.BeginWebAuthnRegistrationResponse{
		OptionsJson:    out.OptionsJSON,
		ExpiresAt:      timestamppb.New(out.ExpiresAt.UTC()),
		ServiceVersion: out.ServiceVersion,
	}, nil
}

// RegisterWebAuthnCredential implements [useradminv1.UserServiceServer].
func (h *userHandler) RegisterWebAuthnCredential(ctx context.Context, req *useradminv1.RegisterWebAuthnCredentialRequest) (*useradminv1.RegisterWebAuthnCredentialResponse, error) {
	actor, err := requireActorFromRequest(ctx, req)
	if err != nil {
		return nil, err
	}

	out, err := h.svc.RegisterWebAuthnCredential(ctx, service.RegisterWebAuthnCredentialInput{
		Actor:           actor,
		AttestationJSON: req.GetAttestationJson(),
	})
	if err != nil {
		return nil, ToGRPCError(err)
	}

	resp := &useradminv1.RegisterWebAuthnCredentialResponse{
		CredentialId:   &commonv1.Uuid{Value: out.CredentialID.String()},
		RecoveryCodes:  out.RecoveryCodes,
		ServiceVersion: out.ServiceVersion,
	}
	if out.UpgradedTokens != nil {
		resp.UpgradedTokens = authTokensToProto(*out.UpgradedTokens)
	}
	return resp, nil
}

// DisableMfa implements [useradminv1.UserServiceServer].
func (h *userHandler) DisableMfa(ctx context.Context, req *useradminv1.DisableMfaRequest) (*useradminv1.DisableMfaResponse, error) {
	actor, err := requireActorFromRequest(ctx, req)
	if err != nil {
		return nil, err
	}

	out, err := h.svc.DisableMFA(ctx, service.DisableMFAInput{
		Actor:           actor,
		CurrentPassword: req.GetCurrentPassword(),
	})
	if err != nil {
		return nil, ToGRPCError(err)
	}

	return &useradminv1.DisableMfaResponse{
		MfaEnabled:     out.MFAEnabled,
		ServiceVersion: out.ServiceVersion,
	}, nil
}

// RegenerateRecoveryCodes implements [useradminv1.UserServiceServer].
func (h *userHandler) RegenerateRecoveryCodes(ctx context.Context, req *useradminv1.RegenerateRecoveryCodesRequest) (*useradminv1.RegenerateRecoveryCodesResponse, error) {
	actor, err := requireActorFromRequest(ctx, req)
	if err != nil {
		return nil, err
	}

	out, err := h.svc.RegenerateRecoveryCodes(ctx, service.RegenerateRecoveryCodesInput{
		Actor:           actor,
		CurrentPassword: req.GetCurrentPassword(),
	})
	if err != nil {
		return nil, ToGRPCError(err)
	}

	return &useradminv1.RegenerateRecoveryCodesResponse{
		RecoveryCodes:  out.RecoveryCodes,
		ServiceVersion: out.ServiceVersion,
	}, nil
}
