// SPDX-License-Identifier: BSD-3-Clause

package service

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/ladrost/princesspink/libs/telemetry"
	"github.com/ladrost/princesspink/libs/uuid"
	"github.com/ladrost/princesspink/services/user-admin/internal/domain"
	"github.com/ladrost/princesspink/services/user-admin/internal/repository"
)

// Transactor coordinates atomic PostgreSQL transactions across repository,
// audit, and outbox operations.
type Transactor interface {
	WithTx(ctx context.Context, isoLevel pgx.TxIsoLevel, fn func(ctx context.Context, tx pgx.Tx) error) error
}

// AuditWriter appends zero-PII encrypted audit entries inside an active
// transaction or connection.
type AuditWriter interface {
	Record(ctx context.Context, db repository.DBTX, entry domain.AuditEntry) (uuid.UUID, error)
}

// OutboxEnqueuer seals and persists non-PII domain events inside the caller's
// PostgreSQL transaction.
type OutboxEnqueuer interface {
	Enqueue(ctx context.Context, db repository.DBTX, event domain.OutboxEvent) (uuid.UUID, error)
}

// ReadinessDependencies groups the live dependency probes registered on
// user-admin's internal /readyz endpoint (ADR-0004, ADR-0018).
type ReadinessDependencies struct {
	// PostgresPing verifies live PostgreSQL 19+ connectivity.
	PostgresPing telemetry.CheckFunc

	// NATSPing verifies live NATS JetStream connectivity.
	NATSPing telemetry.CheckFunc

	// KeyRingCheck verifies an ACTIVE schema DEK is loaded in memory.
	KeyRingCheck telemetry.CheckFunc
}

// RegisterReadinessChecks installs user-admin's dependency probes on rt's
// [telemetry.ProbeRegistry] so Kubernetes startupProbe and readinessProbe
// gates stay accurate during Eco Modus wake-ups and drains (ADR-0018).
func RegisterReadinessChecks(rt *telemetry.Runtime, deps ReadinessDependencies) error {
	if rt == nil {
		return fmt.Errorf("%w: telemetry runtime is nil", domain.ErrInvalidArgument)
	}
	probes := rt.Probes()
	if deps.PostgresPing != nil {
		if err := probes.RegisterReadinessCheck("postgres", deps.PostgresPing); err != nil {
			return fmt.Errorf("register postgres readiness check: %w", err)
		}
	}
	if deps.NATSPing != nil {
		if err := probes.RegisterReadinessCheck("nats", deps.NATSPing); err != nil {
			return fmt.Errorf("register nats readiness check: %w", err)
		}
	}
	if deps.KeyRingCheck != nil {
		if err := probes.RegisterReadinessCheck("encryption_keyring", deps.KeyRingCheck); err != nil {
			return fmt.Errorf("register keyring readiness check: %w", err)
		}
	}
	return nil
}

// Foundation wires shared transactional, zero-PII audit, and encrypted outbox
// collaborators consumed by user-admin's Auth, User, GDPR, RoleGovernance,
// EcoPolicy, Group, and Authorization domain services.
type Foundation struct {
	tx     Transactor
	audit  AuditWriter
	outbox OutboxEnqueuer
}

// NewFoundation constructs a validated [Foundation] bundle.
func NewFoundation(tx Transactor, audit AuditWriter, outbox OutboxEnqueuer) (*Foundation, error) {
	if tx == nil {
		return nil, fmt.Errorf("%w: transactor is nil", domain.ErrInvalidArgument)
	}
	if audit == nil {
		return nil, fmt.Errorf("%w: audit writer is nil", domain.ErrInvalidArgument)
	}
	if outbox == nil {
		return nil, fmt.Errorf("%w: outbox enqueuer is nil", domain.ErrInvalidArgument)
	}
	return &Foundation{
		tx:     tx,
		audit:  audit,
		outbox: outbox,
	}, nil
}

// Transactor returns the configured PostgreSQL transaction coordinator.
func (f *Foundation) Transactor() Transactor {
	return f.tx
}

// Audit returns the configured zero-PII encrypted audit writer.
func (f *Foundation) Audit() AuditWriter {
	return f.audit
}

// Outbox returns the configured transactional encrypted outbox enqueuer.
func (f *Foundation) Outbox() OutboxEnqueuer {
	return f.outbox
}
