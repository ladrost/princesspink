// SPDX-License-Identifier: BSD-3-Clause

package transport

import (
	"fmt"
	"log/slog"

	sharedcfg "github.com/ladrost/princesspink/libs/config"
	"github.com/ladrost/princesspink/libs/proto/grpcutil"
	"github.com/ladrost/princesspink/libs/telemetry"
	svccfg "github.com/ladrost/princesspink/services/user-admin/internal/config"
	"github.com/ladrost/princesspink/services/user-admin/internal/domain"
	"github.com/ladrost/princesspink/services/user-admin/internal/service"
)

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
) (*grpcutil.Server, error) {
	if foundation == nil {
		return nil, fmt.Errorf("%w: service foundation is nil", domain.ErrInvalidArgument)
	}
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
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
		return nil, fmt.Errorf("create user-admin grpc server: %w", err)
	}

	return srv, nil
}
