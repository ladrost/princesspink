// SPDX-License-Identifier: BSD-3-Clause

package service

import (
	"context"
	"fmt"
	"log/slog"
	"strings"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"

	useradminv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/useradmin/v1"
	"github.com/ladrost/princesspink/libs/telemetry"
	"github.com/ladrost/princesspink/libs/uuid"
	"github.com/ladrost/princesspink/services/chat-world-registry/internal/domain"
	"github.com/ladrost/princesspink/services/chat-world-registry/internal/repository"
)

const (
	defaultListPageSize int32 = 25
	maxListPageSize     int32 = 100
)

// RegistryServiceOption customizes [RegistryService] construction.
type RegistryServiceOption func(*RegistryService)

// WithClock overrides the UTC clock (used in deterministic unit tests).
func WithClock(clock Clock) RegistryServiceOption {
	return func(s *RegistryService) {
		if clock != nil {
			s.clock = clock
		}
	}
}

// WithOutboxNotifier registers a wake callback invoked immediately after a
// World Chat Server status/band change commits an outbox row.
func WithOutboxNotifier(notify func()) RegistryServiceOption {
	return func(s *RegistryService) {
		s.notifyOutboxFn = notify
	}
}

// WithRequireAdminMFA configures whether SetWorldServerStatus requires
// MFA-verified SYSTEM_ADMIN callers (defaults to true).
func WithRequireAdminMFA(required bool) RegistryServiceOption {
	return func(s *RegistryService) {
		s.requireAdminMFA = required
	}
}

// ListWorldServersInput specifies inputs for [RegistryService.ListWorldServers].
type ListWorldServersInput struct {
	// Actor optionally identifies the caller for synchronous user-admin RBAC verification.
	Actor *domain.Actor

	// CategoryFilter optionally filters by WorldServerCategory.
	CategoryFilter *domain.WorldServerCategory

	// LanguageFilter optionally filters by BCP-47 language tag.
	LanguageFilter string

	// RegionFilter optionally filters by region code.
	RegionFilter string

	// Cursor holds the optional opaque UUIDv7 pagination cursor.
	Cursor string

	// PageSize requests the maximum number of items (clamped to [1, 100], default 25).
	PageSize int32

	// ExcludeUnavailable omits MAINTENANCE, DRAINING, FULL, and over-capacity realms.
	ExcludeUnavailable bool
}

// GetWorldServerInput specifies inputs for [RegistryService.GetWorldServer].
type GetWorldServerInput struct {
	// WorldServerID optionally selects the server by UUIDv7 identifier.
	WorldServerID *uuid.UUID

	// Slug optionally selects the server by unique lowercase slug.
	Slug string
}

// RecommendWorldServerInput specifies inputs for [RegistryService.RecommendWorldServer].
type RecommendWorldServerInput struct {
	// PreferredCategory optionally biases selection toward this category.
	PreferredCategory *domain.WorldServerCategory

	// PreferredLanguage optionally biases selection toward this BCP-47 language.
	PreferredLanguage string

	// PreferredRegion optionally biases selection toward this region.
	PreferredRegion string

	// UserID identifies the requesting user (required UUIDv7).
	UserID uuid.UserID
}

// RecommendWorldServerOutput captures the chosen realm and deterministic reason.
type RecommendWorldServerOutput struct {
	// Server holds the selected eligible World Chat Server.
	Server domain.WorldServer

	// SelectionReason explains why this server was selected.
	SelectionReason string
}

// UpdateOccupancyInput specifies inputs for [RegistryService.UpdateWorldServerOccupancy].
type UpdateOccupancyInput struct {
	// AbsoluteOccupancy sets the exact connected count when non-nil and >= 0.
	AbsoluteOccupancy *int32

	// WorldServerID identifies the target World Chat Server.
	WorldServerID uuid.UUID

	// CorrelationID propagates request correlation into emitted outbox events.
	CorrelationID uuid.CorrelationID

	// OccupancyDelta applies a signed session adjustment when AbsoluteOccupancy
	// is nil or negative.
	OccupancyDelta int32
}

// SetWorldServerStatusInput specifies inputs for [RegistryService.SetWorldServerStatus].
type SetWorldServerStatusInput struct {
	// Actor identifies the MFA-verified SYSTEM_ADMIN requesting the transition.
	Actor domain.Actor

	// TargetStatus selects ONLINE, DRAINING, or MAINTENANCE.
	TargetStatus domain.WorldServerStatus

	// Rationale documents the mandatory operational audit reason.
	Rationale string

	// WorldServerID identifies the target World Chat Server.
	WorldServerID uuid.UUID
}

// RegistryService implements all business logic for
// princesspink.chat.v1.ChatWorldRegistryService (ADR-0002, ADR-0016, ADR-0024).
type RegistryService struct {
	store            WorldServerStore
	authorizer       Authorizer
	clock            Clock
	logger           *slog.Logger
	notifyOutboxFn   func()
	recommendCounter metric.Int64Counter
	occupancyCounter metric.Int64Counter
	statusCounter    metric.Int64Counter
	serviceVer       string
	requireAdminMFA  bool
}

// NewRegistryService constructs a validated [RegistryService] with optional
// OpenTelemetry low-cardinality metrics when rt is non-nil.
func NewRegistryService(
	store WorldServerStore,
	authorizer Authorizer,
	serviceVersion string,
	logger *slog.Logger,
	rt *telemetry.Runtime,
	opts ...RegistryServiceOption,
) (*RegistryService, error) {
	if store == nil {
		return nil, fmt.Errorf("%w: world server store must not be nil", domain.ErrInvalidArgument)
	}
	if authorizer == nil {
		return nil, fmt.Errorf("%w: authorizer must not be nil", domain.ErrInvalidArgument)
	}
	ver := strings.TrimSpace(serviceVersion)
	if ver == "" {
		ver = "0.0.0"
	}
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}

	svc := &RegistryService{
		store:           store,
		authorizer:      authorizer,
		clock:           systemClock{},
		logger:          logger,
		serviceVer:      ver,
		requireAdminMFA: true,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(svc)
		}
	}

	if err := svc.initMetrics(rt); err != nil {
		return nil, err
	}
	return svc, nil
}

func (s *RegistryService) initMetrics(rt *telemetry.Runtime) error {
	if rt == nil {
		return nil
	}
	meter := rt.MeterProvider().Meter("github.com/ladrost/princesspink/services/chat-world-registry/internal/service")

	var err error
	s.recommendCounter, err = meter.Int64Counter(
		"princesspink_chat_world_registry_recommendations",
		metric.WithDescription("Total World Chat Server recommendation evaluations."),
	)
	if err != nil {
		return fmt.Errorf("create recommendation counter: %w", err)
	}
	s.occupancyCounter, err = meter.Int64Counter(
		"princesspink_chat_world_registry_occupancy_updates",
		metric.WithDescription("Total World Chat Server occupancy updates processed."),
	)
	if err != nil {
		return fmt.Errorf("create occupancy counter: %w", err)
	}
	s.statusCounter, err = meter.Int64Counter(
		"princesspink_chat_world_registry_status_transitions",
		metric.WithDescription("Total SYSTEM_ADMIN World Chat Server status transitions."),
	)
	if err != nil {
		return fmt.Errorf("create status transition counter: %w", err)
	}
	return nil
}

// ServiceVersion returns the embedded semantic version of chat-world-registry.
func (s *RegistryService) ServiceVersion() string {
	return s.serviceVer
}

// ListWorldServers lists registered World Chat Servers with optional language,
// region, category, availability filtering, and UUIDv7 keyset pagination. When
// input.Actor is supplied, RBAC compliance is checked synchronously against
// user-admin (allowing PLAYER, GAME_MASTER, or SYSTEM_ADMIN; denying SCIENTIST).
func (s *RegistryService) ListWorldServers(
	ctx context.Context,
	input ListWorldServersInput,
) (repository.ListWorldServersPage, error) {
	if input.Actor != nil {
		if err := s.authorizeDirectoryActor(ctx, *input.Actor); err != nil {
			return repository.ListWorldServersPage{}, err
		}
	}

	lang, err := domain.NormalizeLanguage(input.LanguageFilter)
	if err != nil {
		return repository.ListWorldServersPage{}, err
	}
	region, err := domain.NormalizeRegion(input.RegionFilter)
	if err != nil {
		return repository.ListWorldServersPage{}, err
	}
	if input.CategoryFilter != nil && !input.CategoryFilter.IsValid() {
		return repository.ListWorldServersPage{}, fmt.Errorf("%w: invalid category_filter %q", domain.ErrInvalidArgument, *input.CategoryFilter)
	}

	limit := clampPageSize(input.PageSize)
	var afterID *uuid.UUID
	if trimmed := strings.TrimSpace(input.Cursor); trimmed != "" {
		parsedCursor, parseErr := uuid.ParseNonNil(trimmed)
		if parseErr != nil {
			return repository.ListWorldServersPage{}, fmt.Errorf("%w: invalid pagination cursor: %w", domain.ErrInvalidArgument, parseErr)
		}
		afterID = &parsedCursor
	}

	return s.store.ListWorldServers(ctx, domain.ListWorldServersFilter{
		Language:           lang,
		Region:             region,
		Category:           input.CategoryFilter,
		ExcludeUnavailable: input.ExcludeUnavailable,
		Limit:              int(limit),
		AfterID:            afterID,
	})
}

// GetWorldServer resolves a single World Chat Server by UUIDv7 identifier or
// normalized slug (or validates both match when both are provided).
func (s *RegistryService) GetWorldServer(ctx context.Context, input GetWorldServerInput) (domain.WorldServer, error) {
	hasID := input.WorldServerID != nil
	hasSlug := strings.TrimSpace(input.Slug) != ""
	if !hasID && !hasSlug {
		return domain.WorldServer{}, fmt.Errorf("%w: world_server_id or slug is required", domain.ErrInvalidArgument)
	}

	var normSlug string
	if hasSlug {
		var err error
		normSlug, err = domain.ValidateSlug(input.Slug)
		if err != nil {
			return domain.WorldServer{}, err
		}
	}

	if hasID {
		if input.WorldServerID.IsNil() {
			return domain.WorldServer{}, fmt.Errorf("%w: world_server_id must not be nil", domain.ErrInvalidArgument)
		}
		srv, err := s.store.GetWorldServerByID(ctx, *input.WorldServerID)
		if err != nil {
			return domain.WorldServer{}, err
		}
		if hasSlug && srv.Slug != normSlug {
			return domain.WorldServer{}, fmt.Errorf("%w: world_server_id and slug refer to different servers", domain.ErrInvalidArgument)
		}
		return srv, nil
	}

	return s.store.GetWorldServerBySlug(ctx, normSlug)
}

// RecommendWorldServer selects an eligible open World Chat Server while
// strictly excluding MAINTENANCE, DRAINING, and FULL realms and balancing
// occupancy across servers matching caller preferences.
func (s *RegistryService) RecommendWorldServer(
	ctx context.Context,
	input RecommendWorldServerInput,
) (RecommendWorldServerOutput, error) {
	if input.UserID.IsNil() {
		return RecommendWorldServerOutput{}, fmt.Errorf("%w: user_id is required", domain.ErrInvalidArgument)
	}
	prefLang, err := domain.NormalizeLanguage(input.PreferredLanguage)
	if err != nil {
		return RecommendWorldServerOutput{}, err
	}
	prefRegion, err := domain.NormalizeRegion(input.PreferredRegion)
	if err != nil {
		return RecommendWorldServerOutput{}, err
	}
	if input.PreferredCategory != nil && !input.PreferredCategory.IsValid() {
		return RecommendWorldServerOutput{}, fmt.Errorf("%w: invalid preferred_category %q", domain.ErrInvalidArgument, *input.PreferredCategory)
	}

	eligible, err := s.store.ListEligibleWorldServers(ctx)
	if err != nil {
		return RecommendWorldServerOutput{}, err
	}

	selected, reason, err := domain.SelectRecommendedWorldServer(eligible, domain.RecommendationPreference{
		Language: prefLang,
		Region:   prefRegion,
		Category: input.PreferredCategory,
	})
	if err != nil {
		s.recordRecommendation(ctx, "unavailable", "NONE")
		return RecommendWorldServerOutput{}, err
	}

	s.recordRecommendation(ctx, "ok", selected.Category.String())
	s.logger.InfoContext(ctx, "recommended world chat server",
		slog.String("user_uuid", input.UserID.String()),
		slog.String("world_server_slug", selected.Slug),
		slog.String("population_band", selected.PopulationBand.String()),
		slog.String("selection_reason", reason),
	)
	return RecommendWorldServerOutput{
		Server:          selected,
		SelectionReason: reason,
	}, nil
}

// GetWorldServerOccupancy fetches the current occupancy and low-cardinality
// population band for worldServerID.
func (s *RegistryService) GetWorldServerOccupancy(
	ctx context.Context,
	worldServerID uuid.UUID,
) (domain.WorldServerOccupancy, error) {
	if worldServerID.IsNil() {
		return domain.WorldServerOccupancy{}, fmt.Errorf("%w: world_server_id must not be nil", domain.ErrInvalidArgument)
	}
	srv, err := s.store.GetWorldServerByID(ctx, worldServerID)
	if err != nil {
		return domain.WorldServerOccupancy{}, err
	}
	return srv.Occupancy(), nil
}

// UpdateWorldServerOccupancy atomically updates connected occupancy on a World
// Chat Server, recomputes its status and low-cardinality [domain.PopulationBand],
// and atomically emits chat.world_server.status_changed whenever status or band
// changes.
func (s *RegistryService) UpdateWorldServerOccupancy(
	ctx context.Context,
	input UpdateOccupancyInput,
) (repository.UpdateOccupancyResult, error) {
	if input.WorldServerID.IsNil() {
		return repository.UpdateOccupancyResult{}, fmt.Errorf("%w: world_server_id must not be nil", domain.ErrInvalidArgument)
	}

	now := s.clock.Now().UTC()
	res, err := s.store.UpdateWorldServerOccupancy(ctx, repository.UpdateOccupancyParams{
		WorldServerID:     input.WorldServerID,
		AbsoluteOccupancy: input.AbsoluteOccupancy,
		OccupancyDelta:    input.OccupancyDelta,
		UpdatedAt:         now,
		BuildOutbox: func(prevStatus domain.WorldServerStatus, updated domain.WorldServer) (domain.OutboxEvent, error) {
			return buildWorldServerStatusChangedOutboxEvent(
				ctx,
				s.serviceVer,
				input.CorrelationID,
				prevStatus,
				updated,
				now,
			)
		},
	})
	if err != nil {
		return repository.UpdateOccupancyResult{}, err
	}

	s.recordOccupancyUpdate(ctx, res.StatusChanged, res.Server.PopulationBand)
	if res.StatusChanged {
		s.notifyOutbox()
	}
	return res, nil
}

// SetWorldServerStatus enforces synchronous MFA-verified SYSTEM_ADMIN
// authorization via user-admin and transitions a World Chat Server between
// ONLINE, DRAINING, and MAINTENANCE with an audited rationale (ADR-0002,
// ADR-0016).
func (s *RegistryService) SetWorldServerStatus(
	ctx context.Context,
	input SetWorldServerStatusInput,
) (domain.WorldServer, error) {
	if input.Actor.UserID.IsNil() {
		return domain.WorldServer{}, fmt.Errorf("%w: authenticated actor is required", domain.ErrUnauthenticated)
	}
	if input.WorldServerID.IsNil() {
		return domain.WorldServer{}, fmt.Errorf("%w: world_server_id must not be nil", domain.ErrInvalidArgument)
	}
	if !input.TargetStatus.IsOperatorSettable() {
		return domain.WorldServer{}, fmt.Errorf("%w: target_status must be ONLINE, DRAINING, or MAINTENANCE", domain.ErrInvalidArgument)
	}
	rationale, err := domain.ValidateRationale(input.Rationale)
	if err != nil {
		return domain.WorldServer{}, err
	}

	resolvedRole, err := s.authorizer.AuthorizeAction(
		ctx,
		input.Actor,
		useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_SYSADMIN_EXECUTE_ACTION,
		&input.WorldServerID,
		s.requireAdminMFA,
	)
	if err != nil {
		return domain.WorldServer{}, err
	}
	if resolvedRole != domain.RoleSystemAdmin {
		return domain.WorldServer{}, fmt.Errorf("%w: SYSTEM_ADMIN role required to set world server status", domain.ErrPermissionDenied)
	}

	now := s.clock.Now().UTC()
	updated, changed, err := s.store.SetWorldServerStatus(ctx, repository.SetWorldServerStatusParams{
		WorldServerID: input.WorldServerID,
		TargetStatus:  input.TargetStatus,
		UpdatedAt:     now,
		BuildOutbox: func(prevStatus domain.WorldServerStatus, saved domain.WorldServer) (domain.OutboxEvent, error) {
			return buildWorldServerStatusChangedOutboxEvent(
				ctx,
				s.serviceVer,
				input.Actor.CorrelationID,
				prevStatus,
				saved,
				now,
			)
		},
	})
	if err != nil {
		return domain.WorldServer{}, err
	}

	s.recordStatusTransition(ctx, updated.Status)
	s.logger.InfoContext(ctx, "system admin updated world server status",
		slog.String("user_uuid", input.Actor.UserID.String()),
		slog.String("world_server_slug", updated.Slug),
		slog.String("new_status", updated.Status.String()),
		slog.Bool("status_changed", changed),
		slog.Int("rationale_len", len(rationale)),
	)
	if changed {
		s.notifyOutbox()
	}
	return updated, nil
}

func (s *RegistryService) authorizeDirectoryActor(ctx context.Context, actor domain.Actor) error {
	if actor.UserID.IsNil() {
		return fmt.Errorf("%w: actor.user_id is required", domain.ErrUnauthenticated)
	}
	if actor.Role == domain.RoleSystemAdmin {
		role, err := s.authorizer.AuthorizeAction(
			ctx,
			actor,
			useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_SYSADMIN_EXECUTE_ACTION,
			nil,
			s.requireAdminMFA,
		)
		if err != nil {
			return err
		}
		if role != domain.RoleSystemAdmin {
			return fmt.Errorf("%w: SYSTEM_ADMIN role mismatch", domain.ErrPermissionDenied)
		}
		return nil
	}

	role, err := s.authorizer.AuthorizeAction(
		ctx,
		actor,
		useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_CHAT_PARTICIPATE,
		nil,
		false,
	)
	if err != nil {
		return err
	}
	if role != domain.RolePlayer && role != domain.RoleGameMaster {
		return fmt.Errorf("%w: role %s cannot query world server directory", domain.ErrPermissionDenied, role)
	}
	return nil
}

func (s *RegistryService) notifyOutbox() {
	if s.notifyOutboxFn != nil {
		s.notifyOutboxFn()
	}
}

func (s *RegistryService) recordRecommendation(ctx context.Context, result, category string) {
	if s.recommendCounter == nil {
		return
	}
	s.recommendCounter.Add(ctx, 1, metric.WithAttributes(
		attribute.String("result", result),
		attribute.String("category", category),
	))
}

func (s *RegistryService) recordOccupancyUpdate(ctx context.Context, statusChanged bool, band domain.PopulationBand) {
	if s.occupancyCounter == nil {
		return
	}
	changedStr := "false"
	if statusChanged {
		changedStr = "true"
	}
	s.occupancyCounter.Add(ctx, 1, metric.WithAttributes(
		attribute.String("status_changed", changedStr),
		attribute.String("population_band", band.String()),
	))
}

func (s *RegistryService) recordStatusTransition(ctx context.Context, target domain.WorldServerStatus) {
	if s.statusCounter == nil {
		return
	}
	s.statusCounter.Add(ctx, 1, metric.WithAttributes(
		attribute.String("target_status", target.String()),
	))
}

func clampPageSize(raw int32) int32 {
	switch {
	case raw <= 0:
		return defaultListPageSize
	case raw > maxListPageSize:
		return maxListPageSize
	default:
		return raw
	}
}
