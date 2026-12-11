// SPDX-License-Identifier: BSD-3-Clause

package service

import (
	"context"
	"log/slog"

	"github.com/ladrost/princesspink/libs/telemetry"
	"github.com/ladrost/princesspink/services/user-admin/internal/domain"
)

// PresenceRecorder records bounded low-cardinality Eco Modus active-role
// session counts onto Prometheus metrics (princesspink_useradmin_active_sessions_by_role;
// ADR-0004, ADR-0018).
type PresenceRecorder interface {
	// SetActiveSessions updates the active-session gauge for role.
	SetActiveSessions(ctx context.Context, role domain.Role, count int64)
}

// TelemetryPresenceRecorder adapts [*telemetry.RolePresenceMetrics] to
// [PresenceRecorder], enforcing strictly bounded RBAC role labels and logging
// metric errors without ever aborting authentication flows.
type TelemetryPresenceRecorder struct {
	metrics *telemetry.RolePresenceMetrics
	logger  *slog.Logger
}

var _ PresenceRecorder = (*TelemetryPresenceRecorder)(nil)

// NewTelemetryPresenceRecorder wraps metrics in a [TelemetryPresenceRecorder].
// If metrics is nil, SetActiveSessions acts as a safe no-op.
func NewTelemetryPresenceRecorder(metrics *telemetry.RolePresenceMetrics, logger *slog.Logger) *TelemetryPresenceRecorder {
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}
	return &TelemetryPresenceRecorder{
		metrics: metrics,
		logger:  logger,
	}
}

// SetActiveSessions updates princesspink_useradmin_active_sessions_by_role{role}.
func (r *TelemetryPresenceRecorder) SetActiveSessions(ctx context.Context, role domain.Role, count int64) {
	if r == nil || r.metrics == nil {
		return
	}
	telRole, ok := domainRoleToTelemetryRole(role)
	if !ok {
		return
	}
	if count < 0 {
		count = 0
	}
	if err := r.metrics.SetActiveSessions(ctx, telRole, count); err != nil {
		r.logger.WarnContext(ctx, "failed to record role presence gauge", slog.String("role", string(role)), slog.String("error", err.Error()))
	}
}

func domainRoleToTelemetryRole(role domain.Role) (telemetry.Role, bool) {
	switch role {
	case domain.RolePlayer:
		return telemetry.RolePlayer, true
	case domain.RoleGameMaster:
		return telemetry.RoleGameMaster, true
	case domain.RoleScientist:
		return telemetry.RoleScientist, true
	case domain.RoleSystemAdmin:
		return telemetry.RoleSystemAdmin, true
	default:
		return "", false
	}
}
