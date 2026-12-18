// SPDX-License-Identifier: BSD-3-Clause

package service

import (
	"context"
	"fmt"
	"strings"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"

	sharedcfg "github.com/ladrost/princesspink/libs/config"
	commonv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/common/v1"
	useradminv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/useradmin/v1"
	"github.com/ladrost/princesspink/libs/proto/grpcutil"
	"github.com/ladrost/princesspink/libs/telemetry"
	"github.com/ladrost/princesspink/libs/uuid"
	svccfg "github.com/ladrost/princesspink/services/chat-world-registry/internal/config"
	"github.com/ladrost/princesspink/services/chat-world-registry/internal/domain"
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
	for _, override := range []struct {
		target *string
		raw    string
	}{
		{&tlsCfg.MinVersion, cfg.ClientTLSMinVersion},
		{&tlsCfg.CertFile, cfg.ClientTLSCertFile},
		{&tlsCfg.KeyFile, cfg.ClientTLSKeyFile},
		{&tlsCfg.CAFile, cfg.ClientTLSCAFile},
		{&tlsCfg.ServerName, cfg.ClientTLSServerName},
	} {
		if trimmed := strings.TrimSpace(override.raw); trimmed != "" {
			*override.target = trimmed
		}
	}
	pq := encCfg.TLSRequirePQ
	tlsCfg.RequirePQ = &pq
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
	if err := a.checkPreconditions(actor); err != nil {
		return "", err
	}

	req := newAuthzRequest(actor, action, targetResourceID, requireMFA)
	resp, err := a.client.AuthorizeAction(ctx, req)
	if err != nil {
		return "", mapAuthzRPCError(action, err)
	}
	return resolveAuthzDecision(resp)
}

func (a *UserAdminAuthorizer) checkPreconditions(actor domain.Actor) error {
	if a == nil || a.client == nil {
		return fmt.Errorf("%w: authorizer is not initialized", domain.ErrFailedPrecondition)
	}
	if actor.UserID.IsNil() {
		return fmt.Errorf("%w: actor.user_id is required", domain.ErrUnauthenticated)
	}
	return nil
}

func newAuthzRequest(
	actor domain.Actor,
	action useradminv1.AuthorizationAction,
	targetResourceID *uuid.UUID,
	requireMFA bool,
) *useradminv1.AuthorizeActionRequest {
	req := &useradminv1.AuthorizeActionRequest{
		Actor:      actorToProto(actor),
		Action:     action,
		RequireMfa: requireMFA,
	}
	if targetResourceID != nil && !targetResourceID.IsNil() {
		req.TargetResourceId = toProtoUUID(*targetResourceID)
	}
	return req
}

func mapAuthzRPCError(action useradminv1.AuthorizationAction, err error) error {
	mapped := map[codes.Code]error{
		codes.Unauthenticated:  domain.ErrUnauthenticated,
		codes.PermissionDenied: domain.ErrPermissionDenied,
		codes.InvalidArgument:  domain.ErrInvalidArgument,
	}
	if sentinel, ok := mapped[status.Code(err)]; ok {
		return fmt.Errorf("%w: %w", sentinel, err)
	}
	return fmt.Errorf("authorize action %s via user-admin: %w", action.String(), err)
}

func resolveAuthzDecision(resp *useradminv1.AuthorizeActionResponse) (domain.Role, error) {
	if !resp.GetAllowed() {
		denial := strings.ToUpper(strings.TrimSpace(resp.GetDenialCode()))
		sentinel := domain.ErrPermissionDenied
		if strings.Contains(denial, "UNAUTHENTICATED") || strings.Contains(denial, "SESSION") {
			sentinel = domain.ErrUnauthenticated
		}
		return "", fmt.Errorf("%w: authorization denied (%s)", sentinel, denial)
	}

	role, err := roleFromProto(resp.GetResolvedRole())
	if err != nil {
		return "", fmt.Errorf("%w: %w", domain.ErrPermissionDenied, err)
	}
	return role, nil
}

func actorToProto(actor domain.Actor) *commonv1.ActorContext {
	out := &commonv1.ActorContext{
		UserId:                  toProtoUUID(actor.UserID.UUID()),
		Role:                    roleToProto(actor.Role),
		MfaVerified:             actor.MFAVerified,
		BootstrapOnboardingOnly: actor.BootstrapOnboardingOnly,
	}
	if !actor.SessionID.IsNil() {
		out.SessionId = toProtoUUID(actor.SessionID)
	}
	if !actor.CorrelationID.IsNil() {
		out.CorrelationId = toProtoUUID(actor.CorrelationID.UUID())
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
		return "", fmt.Errorf("%w: unspecified user role %s", domain.ErrPermissionDenied, role.String())
	}
}
