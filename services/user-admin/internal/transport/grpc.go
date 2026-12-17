// SPDX-License-Identifier: BSD-3-Clause

package transport

import (
	"fmt"
	"log/slog"

	sharedcfg "github.com/ladrost/princesspink/libs/config"
	useradminv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/useradmin/v1"
	"github.com/ladrost/princesspink/libs/proto/grpcutil"
	"github.com/ladrost/princesspink/libs/telemetry"
	svccfg "github.com/ladrost/princesspink/services/user-admin/internal/config"
	"github.com/ladrost/princesspink/services/user-admin/internal/domain"
	"github.com/ladrost/princesspink/services/user-admin/internal/service"
)

// GRPCServerOption registers PrincessPink gRPC service handlers onto the
// server constructed by [NewGRPCServer].
type GRPCServerOption func(*grpcServerOptions)

type grpcServerOptions struct {
	authService           useradminv1.AuthServiceServer
	userService           useradminv1.UserServiceServer
	groupService          useradminv1.GroupServiceServer
	roleGovernanceService useradminv1.RoleGovernanceServiceServer
	ecoPolicyService      useradminv1.EcoPolicyServiceServer
	gdprService           useradminv1.GdprServiceServer
	authorizationService  useradminv1.AuthorizationServiceServer
	serverOpts            []grpcutil.ServerOption
}

// WithGRPCAddr overrides the gRPC bind host and port passed to
// [grpcutil.NewServer]. Port 0 requests an ephemeral OS-assigned port.
func WithGRPCAddr(host string, port int) GRPCServerOption {
	return func(o *grpcServerOptions) {
		o.serverOpts = append(o.serverOpts, grpcutil.WithServerAddr(host, port))
	}
}

// WithAuthService registers a [useradminv1.AuthServiceServer] handler and marks
// princesspink.useradmin.v1.AuthService SERVING on grpc.health.v1.Health.
func WithAuthService(h useradminv1.AuthServiceServer) GRPCServerOption {
	return func(o *grpcServerOptions) {
		o.authService = h
	}
}

// WithUserService registers a [useradminv1.UserServiceServer] handler and marks
// princesspink.useradmin.v1.UserService SERVING on grpc.health.v1.Health.
func WithUserService(h useradminv1.UserServiceServer) GRPCServerOption {
	return func(o *grpcServerOptions) {
		o.userService = h
	}
}

// WithGroupService registers a [useradminv1.GroupServiceServer] handler and marks
// princesspink.useradmin.v1.GroupService SERVING on grpc.health.v1.Health.
func WithGroupService(h useradminv1.GroupServiceServer) GRPCServerOption {
	return func(o *grpcServerOptions) {
		o.groupService = h
	}
}

// WithRoleGovernanceService registers a [useradminv1.RoleGovernanceServiceServer]
// handler and marks princesspink.useradmin.v1.RoleGovernanceService SERVING on
// grpc.health.v1.Health.
func WithRoleGovernanceService(h useradminv1.RoleGovernanceServiceServer) GRPCServerOption {
	return func(o *grpcServerOptions) {
		o.roleGovernanceService = h
	}
}

// WithEcoPolicyService registers a [useradminv1.EcoPolicyServiceServer] handler
// and marks princesspink.useradmin.v1.EcoPolicyService SERVING on
// grpc.health.v1.Health.
func WithEcoPolicyService(h useradminv1.EcoPolicyServiceServer) GRPCServerOption {
	return func(o *grpcServerOptions) {
		o.ecoPolicyService = h
	}
}

// WithGdprService registers a [useradminv1.GdprServiceServer] handler and marks
// princesspink.useradmin.v1.GdprService SERVING on grpc.health.v1.Health.
func WithGdprService(h useradminv1.GdprServiceServer) GRPCServerOption {
	return func(o *grpcServerOptions) {
		o.gdprService = h
	}
}

// WithAuthorizationService registers a [useradminv1.AuthorizationServiceServer]
// handler and marks princesspink.useradmin.v1.AuthorizationService SERVING on
// grpc.health.v1.Health.
func WithAuthorizationService(h useradminv1.AuthorizationServiceServer) GRPCServerOption {
	return func(o *grpcServerOptions) {
		o.authorizationService = h
	}
}

// ServiceSet bundles all seven princesspink.useradmin.v1 domain services
// required by production user-admin serve and full-stack wire tests.
type ServiceSet struct {
	// Auth backs princesspink.useradmin.v1.AuthService.
	Auth *service.AuthService

	// User backs princesspink.useradmin.v1.UserService.
	User *service.UserService

	// Group backs princesspink.useradmin.v1.GroupService.
	Group *service.GroupService

	// RoleGovernance backs princesspink.useradmin.v1.RoleGovernanceService.
	RoleGovernance *service.RoleGovernanceService

	// EcoPolicy backs princesspink.useradmin.v1.EcoPolicyService.
	EcoPolicy *service.EcoPolicyService

	// Gdpr backs princesspink.useradmin.v1.GdprService.
	Gdpr *service.GdprService

	// Authorization backs princesspink.useradmin.v1.AuthorizationService.
	Authorization AuthorizationUseCases
}

// AllServiceOptions constructs gRPC handlers for all seven services in set and
// returns the matching [GRPCServerOption] slice for [NewGRPCServer].
func AllServiceOptions(set ServiceSet) ([]GRPCServerOption, error) {
	authH, err := NewAuthHandler(set.Auth)
	if err != nil {
		return nil, fmt.Errorf("create auth gRPC handler: %w", err)
	}
	userH, err := NewUserHandler(set.User)
	if err != nil {
		return nil, fmt.Errorf("create user gRPC handler: %w", err)
	}
	groupH, err := NewGroupHandler(set.Group)
	if err != nil {
		return nil, fmt.Errorf("create group gRPC handler: %w", err)
	}
	govH, err := NewGovernanceHandler(set.RoleGovernance)
	if err != nil {
		return nil, fmt.Errorf("create role governance gRPC handler: %w", err)
	}
	ecoH, err := NewEcoPolicyHandler(set.EcoPolicy)
	if err != nil {
		return nil, fmt.Errorf("create eco policy gRPC handler: %w", err)
	}
	gdprH, err := NewGdprHandler(set.Gdpr)
	if err != nil {
		return nil, fmt.Errorf("create gdpr gRPC handler: %w", err)
	}
	authzH, err := NewAuthorizationHandler(set.Authorization)
	if err != nil {
		return nil, fmt.Errorf("create authorization gRPC handler: %w", err)
	}
	return []GRPCServerOption{
		WithAuthService(authH),
		WithUserService(userH),
		WithGroupService(groupH),
		WithRoleGovernanceService(govH),
		WithEcoPolicyService(ecoH),
		WithGdprService(gdprH),
		WithAuthorizationService(authzH),
	}, nil
}

// NewGRPCServer constructs user-admin's managed internal gRPC server via
// [grpcutil.NewServer], enforcing mandatory cloud Post-Quantum Hybrid mTLS
// (TLS 1.3), OpenTelemetry tracing, structured logging, panic recovery,
// grpc.health.v1.Health, and Eco Modus readiness drain hooks (ADR-0005,
// ADR-0012, ADR-0018, ADR-0024).
func NewGRPCServer(
	cfg svccfg.Config,
	buildInfo sharedcfg.BuildInfo,
	foundation *service.Foundation,
	logger *slog.Logger,
	rt *telemetry.Runtime,
	serverOpts ...GRPCServerOption,
) (*grpcutil.Server, error) {
	if foundation == nil {
		return nil, fmt.Errorf("%w: service foundation is nil", domain.ErrInvalidArgument)
	}
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}

	var handlerOpts grpcServerOptions
	for _, opt := range serverOpts {
		if opt != nil {
			opt(&handlerOpts)
		}
	}

	opts := []grpcutil.ServerOption{
		grpcutil.WithLogger(logger),
	}
	if rt != nil {
		opts = append(
			opts,
			grpcutil.WithTelemetry(rt),
			grpcutil.WithOnDrain(func() {
				rt.Probes().MarkNotReady()
			}),
		)
	}
	opts = append(opts, handlerOpts.serverOpts...)

	srv, err := grpcutil.NewServer(
		grpcutil.ServerConfig{
			Service: cfg.Service,
			Server:  cfg.Server,
			Build:   buildInfo,
		},
		opts...,
	)
	if err != nil {
		return nil, fmt.Errorf("create user-admin grpc server: %w", err)
	}

	if handlerOpts.authService != nil {
		srv.RegisterService(&useradminv1.AuthService_ServiceDesc, handlerOpts.authService)
	}
	if handlerOpts.userService != nil {
		srv.RegisterService(&useradminv1.UserService_ServiceDesc, handlerOpts.userService)
	}
	if handlerOpts.groupService != nil {
		srv.RegisterService(&useradminv1.GroupService_ServiceDesc, handlerOpts.groupService)
	}
	if handlerOpts.roleGovernanceService != nil {
		srv.RegisterService(&useradminv1.RoleGovernanceService_ServiceDesc, handlerOpts.roleGovernanceService)
	}
	if handlerOpts.ecoPolicyService != nil {
		srv.RegisterService(&useradminv1.EcoPolicyService_ServiceDesc, handlerOpts.ecoPolicyService)
	}
	if handlerOpts.gdprService != nil {
		srv.RegisterService(&useradminv1.GdprService_ServiceDesc, handlerOpts.gdprService)
	}
	if handlerOpts.authorizationService != nil {
		srv.RegisterService(&useradminv1.AuthorizationService_ServiceDesc, handlerOpts.authorizationService)
	}
	return srv, nil
}
