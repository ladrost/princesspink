// SPDX-License-Identifier: BSD-3-Clause

package transport

import (
	"fmt"
	"log/slog"

	sharedcfg "github.com/ladrost/princesspink/libs/config"
	characterv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/character/v1"
	"github.com/ladrost/princesspink/libs/proto/grpcutil"
	"github.com/ladrost/princesspink/libs/telemetry"
	svccfg "github.com/ladrost/princesspink/services/character-registry/internal/config"
	"github.com/ladrost/princesspink/services/character-registry/internal/domain"
	"github.com/ladrost/princesspink/services/character-registry/internal/service"
)

// NewGRPCServer constructs character-registry's managed internal gRPC server
// via [grpcutil.NewServer], enforcing mandatory cloud Post-Quantum Hybrid mTLS
// (TLS 1.3), OpenTelemetry tracing, structured logging, panic recovery,
// grpc.health.v1.Health, and Eco Modus readiness drain hooks (ADR-0005,
// ADR-0012, ADR-0018, ADR-0024).
func NewGRPCServer(
	cfg svccfg.Config,
	buildInfo sharedcfg.BuildInfo,
	svc *service.RegistryService,
	logger *slog.Logger,
	rt *telemetry.Runtime,
) (*grpcutil.Server, error) {
	if svc == nil {
		return nil, fmt.Errorf("%w: registry service is nil", domain.ErrInvalidArgument)
	}
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}

	handler, err := newRegistryHandler(svc)
	if err != nil {
		return nil, fmt.Errorf("create character-registry gRPC handler: %w", err)
	}
	lineageSrv, err := newLineageHandler(svc)
	if err != nil {
		return nil, fmt.Errorf("create lineage gRPC handler: %w", err)
	}
	transferSrv, err := newTransferHandler(svc)
	if err != nil {
		return nil, fmt.Errorf("create transfer gRPC handler: %w", err)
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

	srv, err := grpcutil.NewServer(
		grpcutil.ServerConfig{
			Service: cfg.Service,
			Server:  cfg.Server,
			Build:   buildInfo,
		},
		opts...,
	)
	if err != nil {
		return nil, fmt.Errorf("create character-registry grpc server: %w", err)
	}

	srv.RegisterService(&characterv1.CharacterRegistryService_ServiceDesc, handler)
	srv.RegisterService(&characterv1.LineageService_ServiceDesc, lineageSrv)
	srv.RegisterService(&characterv1.CharacterTransferService_ServiceDesc, transferSrv)
	return srv, nil
}
