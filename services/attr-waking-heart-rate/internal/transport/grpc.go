// SPDX-License-Identifier: BSD-3-Clause

package transport

import (
	"fmt"
	"log/slog"

	sharedcfg "github.com/ladrost/princesspink/libs/config"
	attributev1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/attribute/v1"
	"github.com/ladrost/princesspink/libs/proto/grpcutil"
	"github.com/ladrost/princesspink/libs/telemetry"
	svccfg "github.com/ladrost/princesspink/services/attr-waking-heart-rate/internal/config"
	"github.com/ladrost/princesspink/services/attr-waking-heart-rate/internal/domain"
	"github.com/ladrost/princesspink/services/attr-waking-heart-rate/internal/service"
)

// NewGRPCServer constructs attr-waking-heart-rate's managed internal gRPC
// server via [grpcutil.NewServer], enforcing mandatory cloud Post-Quantum
// Hybrid mTLS (TLS 1.3), OpenTelemetry tracing, structured logging, panic
// recovery, grpc.health.v1.Health, and Eco Modus readiness drain hooks
// (ADR-0005, ADR-0012, ADR-0018, ADR-0024).
func NewGRPCServer(
	cfg svccfg.Config,
	buildInfo sharedcfg.BuildInfo,
	calc *service.Calculator,
	logger *slog.Logger,
	rt *telemetry.Runtime,
) (*grpcutil.Server, error) {
	if calc == nil {
		return nil, fmt.Errorf("%w: calculator service is nil", domain.ErrInvalidArgument)
	}
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}

	handler := &calculatorHandler{calc: calc}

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
		return nil, fmt.Errorf("create attr-waking-heart-rate grpc server: %w", err)
	}

	srv.RegisterService(&attributev1.AttributeCalculatorService_ServiceDesc, handler)
	return srv, nil
}
