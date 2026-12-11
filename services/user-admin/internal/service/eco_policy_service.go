// SPDX-License-Identifier: BSD-3-Clause

package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"sort"
	"time"

	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/ladrost/princesspink/libs/logging"
	commonv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/common/v1"
	useradminv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/useradmin/v1"
	"github.com/ladrost/princesspink/libs/uuid"
	svccfg "github.com/ladrost/princesspink/services/user-admin/internal/config"
	"github.com/ladrost/princesspink/services/user-admin/internal/domain"
	"github.com/ladrost/princesspink/services/user-admin/internal/repository"
)

// EcoPolicyServiceDeps bundles dependencies for [NewEcoPolicyService].
type EcoPolicyServiceDeps struct {
	// Config holds validated user-admin runtime configuration.
	Config svccfg.Config

	// ServiceVersion is the embedded user-admin build SemVer.
	ServiceVersion string

	// ReadDB is the non-transactional read pool (nil permitted for in-memory tests).
	ReadDB repository.DBTX

	// Transactor executes atomic PostgreSQL transactions.
	Transactor Transactor

	// Users verifies live SYSTEM_ADMIN actor identity, status, and MFA enrollment.
	Users GovernanceUserStore

	// Sessions verifies live actor sessions and counts active FULL role presence.
	Sessions GovernanceSessionStore

	// Groups provides CountActiveGroups for active-campaign scale-down reconciliation.
	Groups GroupGovernanceStore

	// EcoPolicies persists singleton user_admin.eco_mode_policies with Tier 3 encryption.
	EcoPolicies EcoPolicyStore

	// Prewarming optionally supplies non-PII post-password pre-MFA challenge counts.
	Prewarming PrewarmingCounter

	// Audit appends immutable zero-PII records into user_admin.audit_logs.
	Audit AuditWriter

	// Outbox enqueues eco.config.updated events into user_admin.outbox_events.
	Outbox OutboxEnqueuer

	// Logger writes structured non-PII service logs (defaults to discard).
	Logger *slog.Logger

	// Now overrides the UTC wall clock for deterministic testing.
	Now func() time.Time
}

// GetEcoModePolicyInput carries parameters for [EcoPolicyService.GetEcoModePolicy].
type GetEcoModePolicyInput struct {
	// Actor optionally identifies an authenticated SYSTEM_ADMIN caller.
	// Nil is permitted exclusively for internal mTLS eco-orchestrator reconciliation.
	Actor *Actor

	// CorrelationID links internal reconciliation calls across logs and spans.
	CorrelationID uuid.CorrelationID
}

// GetEcoModePolicyOutput returns the authoritative Eco Modus policy.
type GetEcoModePolicyOutput struct {
	// Policy is the active Eco Modus profile and tier overrides.
	Policy domain.EcoModePolicy

	// ServiceVersion is the embedded user-admin SemVer string.
	ServiceVersion string
}

// UpdateEcoModePolicyInput carries parameters for [EcoPolicyService.UpdateEcoModePolicy].
type UpdateEcoModePolicyInput struct {
	// Actor must be an MFA-verified ACTIVE SYSTEM_ADMIN with FULL session scope.
	Actor Actor

	// Profile selects OFF, BALANCED, or DEEP_ECO.
	Profile domain.EcoModeProfile

	// TierOverrides replaces bounded per-tier cooldown overrides (never CORE).
	TierOverrides []domain.EcoTierOverride

	// Rationale records mandatory administrative justification (zero-violence/zero-nudity checked).
	Rationale string
}

// UpdateEcoModePolicyOutput returns the newly saved Eco Modus policy.
type UpdateEcoModePolicyOutput struct {
	// Policy is the persisted Eco Modus policy.
	Policy domain.EcoModePolicy

	// ServiceVersion is the embedded user-admin SemVer string.
	ServiceVersion string
}

// PinTierAwakeInput carries parameters for [EcoPolicyService.PinTierAwake].
type PinTierAwakeInput struct {
	// Actor must be an MFA-verified ACTIVE SYSTEM_ADMIN with FULL session scope.
	Actor Actor

	// Tier identifies the on-demand tier to pin awake (never CORE).
	Tier domain.EcoTier

	// PinAwakeUntil is the mandatory bounded auto-expiry UTC timestamp ([15m, 24h] from now).
	PinAwakeUntil time.Time

	// Reason records mandatory operational justification (sealed via Tier 3 _ppenc JSONB).
	Reason string
}

// PinTierAwakeOutput returns the updated Eco Modus policy carrying the active pin.
type PinTierAwakeOutput struct {
	// Policy is the persisted Eco Modus policy.
	Policy domain.EcoModePolicy

	// ServiceVersion is the embedded user-admin SemVer string.
	ServiceVersion string
}

// UnpinTierInput carries parameters for [EcoPolicyService.UnpinTier].
type UnpinTierInput struct {
	// Actor must be an MFA-verified ACTIVE SYSTEM_ADMIN with FULL session scope.
	Actor Actor

	// Tier identifies the on-demand tier whose manual wake pin is cleared.
	Tier domain.EcoTier

	// Reason records mandatory operational justification.
	Reason string
}

// UnpinTierOutput returns the updated Eco Modus policy with the pin cleared.
type UnpinTierOutput struct {
	// Policy is the persisted Eco Modus policy.
	Policy domain.EcoModePolicy

	// ServiceVersion is the embedded user-admin SemVer string.
	ServiceVersion string
}

// GetActiveRolePresenceInput carries parameters for [EcoPolicyService.GetActiveRolePresence].
type GetActiveRolePresenceInput struct {
	// CorrelationID optionally links eco-orchestrator reconciliation logs.
	CorrelationID uuid.CorrelationID
}

// GetActiveRolePresenceOutput holds strictly non-PII role session counts and
// active Group count for eco-orchestrator startup and periodic reconciliation
// (ADR-0018).
type GetActiveRolePresenceOutput struct {
	// RoleCounts lists active FULL and prewarming session counts per bounded role.
	RoleCounts []domain.RolePresenceCount

	// ActiveGroupCount counts Groups currently in ACTIVE status.
	ActiveGroupCount int32

	// EvaluatedAt is the UTC evaluation timestamp.
	EvaluatedAt time.Time

	// ServiceVersion is the embedded user-admin SemVer string.
	ServiceVersion string
}

// EcoPolicyService implements MFA-verified SYSTEM_ADMIN Eco Modus policy
// management (user_admin.eco_mode_policies, RETURNING OLD/NEW audit, and
// eco.config.updated outbox) plus internal non-PII active role presence
// reconciliation for eco-orchestrator (ADR-0018, ADR-0024).
type EcoPolicyService struct {
	cfg        svccfg.Config
	version    string
	readDB     repository.DBTX
	tx         Transactor
	users      GovernanceUserStore
	sessions   GovernanceSessionStore
	groups     GroupGovernanceStore
	eco        EcoPolicyStore
	prewarming PrewarmingCounter
	audit      AuditWriter
	outbox     OutboxEnqueuer
	logger     *slog.Logger
	nowFn      func() time.Time
}

// NewEcoPolicyService validates dependencies and constructs an [EcoPolicyService].
func NewEcoPolicyService(deps EcoPolicyServiceDeps) (*EcoPolicyService, error) {
	if deps.Transactor == nil || deps.Users == nil || deps.Sessions == nil ||
		deps.Groups == nil || deps.EcoPolicies == nil || deps.Audit == nil || deps.Outbox == nil {
		return nil, fmt.Errorf("%w: missing required EcoPolicyService dependencies", domain.ErrInvalidArgument)
	}
	ver := deps.ServiceVersion
	if ver == "" {
		ver = "0.0.0-dev"
	}
	logger := deps.Logger
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}
	nowFn := deps.Now
	if nowFn == nil {
		nowFn = time.Now
	}
	return &EcoPolicyService{
		cfg:        deps.Config,
		version:    ver,
		readDB:     deps.ReadDB,
		tx:         deps.Transactor,
		users:      deps.Users,
		sessions:   deps.Sessions,
		groups:     deps.Groups,
		eco:        deps.EcoPolicies,
		prewarming: deps.Prewarming,
		audit:      deps.Audit,
		outbox:     deps.Outbox,
		logger:     logger,
		nowFn:      nowFn,
	}, nil
}

func (s *EcoPolicyService) now() time.Time {
	return s.nowFn().UTC()
}

func (s *EcoPolicyService) presenceTTL() time.Duration {
	accessTTL := s.cfg.JWT.AccessTokenTTL
	if accessTTL <= 0 {
		accessTTL = 10 * time.Minute
	}
	grace := s.cfg.AuthPolicy.SessionPresenceGrace
	if grace <= 0 {
		grace = 2 * time.Minute
	}
	return accessTTL + grace
}

func (s *EcoPolicyService) defaultProfile() domain.EcoModeProfile {
	if p, err := domain.ParseEcoModeProfile(string(s.cfg.EcoMode.Profile)); err == nil {
		return p
	}
	return domain.EcoModeProfileBalanced
}

// GetEcoModePolicy returns the authoritative Eco Modus policy for either an
// MFA-verified SYSTEM_ADMIN caller or an internal mTLS eco-orchestrator
// reconciliation call (when in.Actor == nil). Non-admin actors receive
// [domain.ErrPermissionDenied].
func (s *EcoPolicyService) GetEcoModePolicy(ctx context.Context, in GetEcoModePolicyInput) (GetEcoModePolicyOutput, error) {
	now := s.now()
	if in.Actor != nil {
		ctx, _ = resolveCorrelationID(ctx, in.Actor.CorrelationID)
		if _, err := verifySystemAdminActor(ctx, s.readDB, s.users, s.sessions, s.cfg.AuthPolicy, *in.Actor, now); err != nil {
			return GetEcoModePolicyOutput{}, err
		}
	} else {
		ctx, _ = resolveCorrelationID(ctx, in.CorrelationID)
	}

	policy, err := s.eco.GetEcoModePolicy(ctx, s.readDB)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return GetEcoModePolicyOutput{
				Policy: domain.EcoModePolicy{
					Profile: s.defaultProfile(),
				},
				ServiceVersion: s.version,
			}, nil
		}
		return GetEcoModePolicyOutput{}, fmt.Errorf("load eco mode policy: %w", err)
	}

	return GetEcoModePolicyOutput{
		Policy:         policy,
		ServiceVersion: s.version,
	}, nil
}

// UpdateEcoModePolicy updates the authoritative Eco Modus profile and bounded
// per-tier cooldown overrides on behalf of an MFA-verified SYSTEM_ADMIN,
// recording a PostgreSQL 19 RETURNING OLD, NEW zero-PII audit entry and
// broadcasting eco.config.updated via transactional outbox (ADR-0018, ADR-0024).
func (s *EcoPolicyService) UpdateEcoModePolicy(ctx context.Context, in UpdateEcoModePolicyInput) (UpdateEcoModePolicyOutput, error) {
	ctx, corrID := resolveCorrelationID(ctx, in.Actor.CorrelationID)
	now := s.now()

	if !in.Profile.IsValid() {
		return UpdateEcoModePolicyOutput{}, fmt.Errorf("%w: valid eco mode profile is required", domain.ErrInvalidArgument)
	}
	if _, err := domain.ValidateRequiredSafeText("rationale", in.Rationale, domain.MinGovernanceRationaleLength, domain.MaxGovernanceRationaleLength); err != nil {
		return UpdateEcoModePolicyOutput{}, err
	}
	cleanedOverrides, err := domain.ValidateEcoTierOverrides(in.TierOverrides, now)
	if err != nil {
		return UpdateEcoModePolicyOutput{}, err
	}

	adminUser, err := verifySystemAdminActor(ctx, s.readDB, s.users, s.sessions, s.cfg.AuthPolicy, in.Actor, now)
	if err != nil {
		return UpdateEcoModePolicyOutput{}, err
	}
	ctx = logging.WithUserID(ctx, adminUser.ID)

	var updated domain.EcoModePolicy
	err = runTx(ctx, s.tx, func(txCtx context.Context, tx repository.DBTX) error {
		tr, upsertErr := s.eco.UpsertEcoModePolicy(txCtx, tx, domain.EcoModePolicy{
			Profile:          in.Profile,
			TierOverrides:    cleanedOverrides,
			UpdatedByAdminID: adminUser.ID,
			UpdatedAt:        now,
		})
		if upsertErr != nil {
			return upsertErr
		}
		updated = tr.Policy

		var oldMap map[string]any
		if tr.HasOld {
			oldMap = tr.Old.ToAuditMap()
		}
		role := adminUser.Role
		if auditErr := recordAudit(txCtx, s.audit, tx, domain.AuditEntry{
			ActorUserID:    &adminUser.ID,
			ActorRole:      &role,
			Action:         "ECO_POLICY_UPDATED",
			TargetType:     "eco_mode_policy",
			CorrelationID:  corrID,
			ServiceVersion: s.version,
			OldState:       oldMap,
			NewState:       tr.New.ToAuditMap(),
			Metadata: map[string]any{
				"profile":           updated.Profile,
				"override_count":    tr.New.OverrideCount,
				"pinned_tier_count": tr.New.PinnedTierCount,
				"reason_code":       "ADMIN_ECO_POLICY_UPDATED",
			},
		}); auditErr != nil {
			return auditErr
		}

		return enqueueDomainEvent(txCtx, s.outbox, tx, SubjectEcoConfigUpdated, s.version, corrID, now, &useradminv1.EcoConfigUpdatedEvent{
			Policy: EcoModePolicyToProto(updated),
		})
	})
	if err != nil {
		return UpdateEcoModePolicyOutput{}, err
	}

	s.logger.InfoContext(ctx, "eco mode policy updated", slog.String("profile", updated.Profile.String()))
	return UpdateEcoModePolicyOutput{
		Policy:         updated,
		ServiceVersion: s.version,
	}, nil
}

// PinTierAwake temporarily pins a single on-demand Eco Modus tier awake until
// a bounded UTC auto-expiry deadline in [15m, 24h] from now on behalf of an
// MFA-verified SYSTEM_ADMIN (ADR-0018, ADR-0024).
func (s *EcoPolicyService) PinTierAwake(ctx context.Context, in PinTierAwakeInput) (PinTierAwakeOutput, error) {
	ctx, corrID := resolveCorrelationID(ctx, in.Actor.CorrelationID)
	now := s.now()

	if !in.Tier.IsOnDemand() {
		return PinTierAwakeOutput{}, fmt.Errorf("%w: tier %q must be an on-demand Eco Modus tier (Tier 0 CORE is always on)", domain.ErrInvalidArgument, in.Tier)
	}
	if err := domain.ValidateEcoPinExpiry(in.PinAwakeUntil, now); err != nil {
		return PinTierAwakeOutput{}, err
	}
	cleanReason, err := domain.ValidateRequiredSafeText("reason", in.Reason, domain.MinGovernanceRationaleLength, domain.MaxGovernanceRationaleLength)
	if err != nil {
		return PinTierAwakeOutput{}, err
	}

	adminUser, err := verifySystemAdminActor(ctx, s.readDB, s.users, s.sessions, s.cfg.AuthPolicy, in.Actor, now)
	if err != nil {
		return PinTierAwakeOutput{}, err
	}
	ctx = logging.WithUserID(ctx, adminUser.ID)

	pinUntil := in.PinAwakeUntil.UTC()
	var updated domain.EcoModePolicy
	err = runTx(ctx, s.tx, func(txCtx context.Context, tx repository.DBTX) error {
		current, getErr := s.eco.GetEcoModePolicyForUpdate(txCtx, tx)
		if getErr != nil {
			if !errors.Is(getErr, domain.ErrNotFound) {
				return getErr
			}
			current = domain.EcoModePolicy{
				Profile: s.defaultProfile(),
			}
		}

		nextOverrides := upsertTierPin(current.TierOverrides, in.Tier, pinUntil, cleanReason)
		tr, upsertErr := s.eco.UpsertEcoModePolicy(txCtx, tx, domain.EcoModePolicy{
			Profile:          current.Profile,
			TierOverrides:    nextOverrides,
			UpdatedByAdminID: adminUser.ID,
			UpdatedAt:        now,
		})
		if upsertErr != nil {
			return upsertErr
		}
		updated = tr.Policy

		var oldMap map[string]any
		if tr.HasOld {
			oldMap = tr.Old.ToAuditMap()
		}
		role := adminUser.Role
		if auditErr := recordAudit(txCtx, s.audit, tx, domain.AuditEntry{
			ActorUserID:    &adminUser.ID,
			ActorRole:      &role,
			Action:         "ECO_TIER_PINNED",
			TargetType:     "eco_mode_policy",
			CorrelationID:  corrID,
			ServiceVersion: s.version,
			OldState:       oldMap,
			NewState:       tr.New.ToAuditMap(),
			Metadata: map[string]any{
				"profile":         updated.Profile,
				"tier":            in.Tier,
				"pin_awake_until": pinUntil.Format(time.RFC3339Nano),
				"reason_code":     "ADMIN_ECO_TIER_PINNED",
			},
		}); auditErr != nil {
			return auditErr
		}

		return enqueueDomainEvent(txCtx, s.outbox, tx, SubjectEcoConfigUpdated, s.version, corrID, now, &useradminv1.EcoConfigUpdatedEvent{
			Policy: EcoModePolicyToProto(updated),
		})
	})
	if err != nil {
		return PinTierAwakeOutput{}, err
	}

	s.logger.InfoContext(ctx, "eco tier pinned awake", slog.String("tier", in.Tier.String()), slog.Time("pin_awake_until", pinUntil))
	return PinTierAwakeOutput{
		Policy:         updated,
		ServiceVersion: s.version,
	}, nil
}

// UnpinTier clears an active manual wake pin on an on-demand Eco Modus tier
// while preserving any configured cooldown overrides on behalf of an
// MFA-verified SYSTEM_ADMIN (ADR-0018).
func (s *EcoPolicyService) UnpinTier(ctx context.Context, in UnpinTierInput) (UnpinTierOutput, error) {
	ctx, corrID := resolveCorrelationID(ctx, in.Actor.CorrelationID)
	now := s.now()

	if !in.Tier.IsOnDemand() {
		return UnpinTierOutput{}, fmt.Errorf("%w: tier %q must be an on-demand Eco Modus tier (Tier 0 CORE is always on)", domain.ErrInvalidArgument, in.Tier)
	}
	if _, err := domain.ValidateRequiredSafeText("reason", in.Reason, domain.MinGovernanceRationaleLength, domain.MaxGovernanceRationaleLength); err != nil {
		return UnpinTierOutput{}, err
	}

	adminUser, err := verifySystemAdminActor(ctx, s.readDB, s.users, s.sessions, s.cfg.AuthPolicy, in.Actor, now)
	if err != nil {
		return UnpinTierOutput{}, err
	}
	ctx = logging.WithUserID(ctx, adminUser.ID)

	var updated domain.EcoModePolicy
	err = runTx(ctx, s.tx, func(txCtx context.Context, tx repository.DBTX) error {
		current, getErr := s.eco.GetEcoModePolicyForUpdate(txCtx, tx)
		if getErr != nil {
			if !errors.Is(getErr, domain.ErrNotFound) {
				return getErr
			}
			current = domain.EcoModePolicy{
				Profile: s.defaultProfile(),
			}
		}

		nextOverrides := clearTierPin(current.TierOverrides, in.Tier)
		tr, upsertErr := s.eco.UpsertEcoModePolicy(txCtx, tx, domain.EcoModePolicy{
			Profile:          current.Profile,
			TierOverrides:    nextOverrides,
			UpdatedByAdminID: adminUser.ID,
			UpdatedAt:        now,
		})
		if upsertErr != nil {
			return upsertErr
		}
		updated = tr.Policy

		var oldMap map[string]any
		if tr.HasOld {
			oldMap = tr.Old.ToAuditMap()
		}
		role := adminUser.Role
		if auditErr := recordAudit(txCtx, s.audit, tx, domain.AuditEntry{
			ActorUserID:    &adminUser.ID,
			ActorRole:      &role,
			Action:         "ECO_TIER_UNPINNED",
			TargetType:     "eco_mode_policy",
			CorrelationID:  corrID,
			ServiceVersion: s.version,
			OldState:       oldMap,
			NewState:       tr.New.ToAuditMap(),
			Metadata: map[string]any{
				"profile":     updated.Profile,
				"tier":        in.Tier,
				"reason_code": "ADMIN_ECO_TIER_UNPINNED",
			},
		}); auditErr != nil {
			return auditErr
		}

		return enqueueDomainEvent(txCtx, s.outbox, tx, SubjectEcoConfigUpdated, s.version, corrID, now, &useradminv1.EcoConfigUpdatedEvent{
			Policy: EcoModePolicyToProto(updated),
		})
	})
	if err != nil {
		return UnpinTierOutput{}, err
	}

	s.logger.InfoContext(ctx, "eco tier wake pin cleared", slog.String("tier", in.Tier.String()))
	return UnpinTierOutput{
		Policy:         updated,
		ServiceVersion: s.version,
	}, nil
}

// GetActiveRolePresence computes strictly non-PII active FULL session counts,
// unexpired pre-MFA prewarming session counts per bounded RBAC role, and the
// live count of ACTIVE campaign Groups for eco-orchestrator startup and
// periodic reconciliation (ADR-0018).
func (s *EcoPolicyService) GetActiveRolePresence(ctx context.Context, in GetActiveRolePresenceInput) (GetActiveRolePresenceOutput, error) {
	ctx, _ = resolveCorrelationID(ctx, in.CorrelationID)
	now := s.now()
	cutoff := now.Add(-s.presenceTTL())

	var prewarmMap map[domain.Role]int64
	if s.prewarming != nil {
		var err error
		prewarmMap, err = s.prewarming.CountPrewarmingByRole(ctx, now)
		if err != nil {
			return GetActiveRolePresenceOutput{}, fmt.Errorf("count prewarming sessions by role: %w", err)
		}
	}

	roles := []domain.Role{
		domain.RolePlayer,
		domain.RoleGameMaster,
		domain.RoleSystemAdmin,
		domain.RoleScientist,
	}
	counts := make([]domain.RolePresenceCount, 0, len(roles))
	for _, role := range roles {
		activeCnt, err := s.sessions.CountActivePresenceByRole(ctx, s.readDB, role, cutoff, now)
		if err != nil {
			return GetActiveRolePresenceOutput{}, fmt.Errorf("count active presence for %s: %w", role, err)
		}
		counts = append(counts, domain.RolePresenceCount{
			Role:                   role,
			ActiveSessionCount:     clampInt64ToInt32(activeCnt),
			PrewarmingSessionCount: clampInt64ToInt32(prewarmMap[role]),
		})
	}

	activeGroups, err := s.groups.CountActiveGroups(ctx, s.readDB)
	if err != nil {
		return GetActiveRolePresenceOutput{}, fmt.Errorf("count active groups: %w", err)
	}

	return GetActiveRolePresenceOutput{
		RoleCounts:       counts,
		ActiveGroupCount: clampInt64ToInt32(activeGroups),
		EvaluatedAt:      now,
		ServiceVersion:   s.version,
	}, nil
}

func upsertTierPin(existing []domain.EcoTierOverride, tier domain.EcoTier, pinUntil time.Time, reason string) []domain.EcoTierOverride {
	out := make([]domain.EcoTierOverride, 0, len(existing)+1)
	found := false
	for _, ov := range existing {
		cp := ov.Clone()
		if cp.Tier == tier {
			ts := pinUntil.UTC()
			cp.PinAwakeUntil = &ts
			cp.PinReason = reason
			found = true
		}
		out = append(out, cp)
	}
	if !found {
		ts := pinUntil.UTC()
		out = append(out, domain.EcoTierOverride{
			Tier:          tier,
			PinAwakeUntil: &ts,
			PinReason:     reason,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Tier.Order() < out[j].Tier.Order()
	})
	return out
}

func clearTierPin(existing []domain.EcoTierOverride, tier domain.EcoTier) []domain.EcoTierOverride {
	out := make([]domain.EcoTierOverride, 0, len(existing))
	for _, ov := range existing {
		cp := ov.Clone()
		if cp.Tier == tier {
			cp.PinAwakeUntil = nil
			cp.PinReason = ""
			if !cp.HasActiveOverride() {
				continue
			}
		}
		out = append(out, cp)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Tier.Order() < out[j].Tier.Order()
	})
	return out
}

func clampInt64ToInt32(v int64) int32 {
	if v <= 0 {
		return 0
	}
	if v > math.MaxInt32 {
		return math.MaxInt32
	}
	return int32(v)
}

// EcoModePolicyToProto serializes a [domain.EcoModePolicy] into its wire
// [useradminv1.EcoModePolicy] message for outbox events and gRPC responses.
func EcoModePolicyToProto(p domain.EcoModePolicy) *useradminv1.EcoModePolicy {
	pbOverrides := make([]*useradminv1.EcoTierOverride, 0, len(p.TierOverrides))
	for _, ov := range p.TierOverrides {
		item := &useradminv1.EcoTierOverride{
			Tier:      ecoTierToProto(ov.Tier),
			PinReason: ov.PinReason,
		}
		if ov.IdleCooldown != nil {
			item.IdleCooldown = durationpb.New(*ov.IdleCooldown)
		}
		if ov.LogoutCooldown != nil {
			item.LogoutCooldown = durationpb.New(*ov.LogoutCooldown)
		}
		if ov.PinAwakeUntil != nil {
			item.PinAwakeUntil = timestamppb.New(ov.PinAwakeUntil.UTC())
		}
		pbOverrides = append(pbOverrides, item)
	}
	pb := &useradminv1.EcoModePolicy{
		Profile:       ecoModeProfileToProto(p.Profile),
		TierOverrides: pbOverrides,
	}
	if !p.UpdatedByAdminID.IsNil() {
		pb.UpdatedByAdminId = &commonv1.Uuid{Value: p.UpdatedByAdminID.String()}
	}
	if !p.UpdatedAt.IsZero() {
		pb.UpdatedAt = timestamppb.New(p.UpdatedAt.UTC())
	}
	return pb
}

func ecoModeProfileToProto(p domain.EcoModeProfile) commonv1.EcoModeProfile {
	switch p {
	case domain.EcoModeProfileOff:
		return commonv1.EcoModeProfile_ECO_MODE_PROFILE_OFF
	case domain.EcoModeProfileBalanced:
		return commonv1.EcoModeProfile_ECO_MODE_PROFILE_BALANCED
	case domain.EcoModeProfileDeepEco:
		return commonv1.EcoModeProfile_ECO_MODE_PROFILE_DEEP_ECO
	default:
		return commonv1.EcoModeProfile_ECO_MODE_PROFILE_UNSPECIFIED
	}
}

func ecoTierToProto(t domain.EcoTier) commonv1.EcoTier {
	switch t {
	case domain.EcoTierCore:
		return commonv1.EcoTier_ECO_TIER_CORE
	case domain.EcoTierStatistics:
		return commonv1.EcoTier_ECO_TIER_STATISTICS
	case domain.EcoTierGameplaySheets:
		return commonv1.EcoTier_ECO_TIER_GAMEPLAY_SHEETS
	case domain.EcoTierChat:
		return commonv1.EcoTier_ECO_TIER_CHAT
	case domain.EcoTierSimulationControl:
		return commonv1.EcoTier_ECO_TIER_SIMULATION_CONTROL
	case domain.EcoTierSimulationWorkers:
		return commonv1.EcoTier_ECO_TIER_SIMULATION_WORKERS
	default:
		return commonv1.EcoTier_ECO_TIER_UNSPECIFIED
	}
}
