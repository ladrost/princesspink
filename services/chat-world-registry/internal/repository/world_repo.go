// SPDX-License-Identifier: BSD-3-Clause

package repository

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ladrost/princesspink/libs/uuid"
	"github.com/ladrost/princesspink/services/chat-world-registry/internal/domain"
)

// SeedWorldServerParams specifies inputs for idempotent starter World Chat
// Server and GLOBAL channel creation during `chat-world-registry bootstrap`.
type SeedWorldServerParams struct {
	// Slug is the unique lowercase machine slug (for example, "world-global-1").
	Slug string

	// DisplayName is the visible realm name.
	DisplayName string

	// Region identifies the geographic or logical realm region.
	Region string

	// Language identifies the normalized BCP-47 realm language tag.
	Language string

	// Category classifies GENERAL, ROLEPLAY, SCIENCE, or NEWCOMER focus.
	Category domain.WorldServerCategory

	// Status specifies initial operational status (normally ONLINE).
	Status domain.WorldServerStatus

	// MaxCapacity specifies the positive concurrent user capacity ceiling.
	MaxCapacity int32
}

// ListWorldServersPage holds one UUIDv7 keyset-paginated slice of
// [domain.WorldServer] records.
type ListWorldServersPage struct {
	// Servers lists the matching World Chat Servers ordered by ID ascending.
	Servers []domain.WorldServer

	// NextCursor holds the opaque UUIDv7 ID of the last returned server when
	// HasMore is true.
	NextCursor string

	// HasMore reports whether additional servers exist beyond this page.
	HasMore bool
}

// UpdateOccupancyParams specifies inputs for atomically updating active session
// occupancy on a World Chat Server and optionally enqueueing a status-change
// outbox event.
type UpdateOccupancyParams struct {
	// AbsoluteOccupancy overrides active occupancy when non-nil and >= 0.
	AbsoluteOccupancy *int32

	// BuildOutbox constructs the transactional encrypted outbox event whenever
	// status or PopulationBand transitions during the update.
	BuildOutbox func(prevStatus domain.WorldServerStatus, updated domain.WorldServer) (domain.OutboxEvent, error)

	// UpdatedAt records the UTC observation timestamp.
	UpdatedAt time.Time

	// WorldServerID identifies the target World Chat Server.
	WorldServerID uuid.UUID

	// OccupancyDelta applies a signed session adjustment when AbsoluteOccupancy
	// is nil or negative.
	OccupancyDelta int32
}

// UpdateOccupancyResult reports the persisted [domain.WorldServer] and whether
// its operational status or [domain.PopulationBand] transitioned.
type UpdateOccupancyResult struct {
	// Server holds the updated World Chat Server metadata and occupancy.
	Server domain.WorldServer

	// StatusChanged is true when Status or PopulationBand changed on this update.
	StatusChanged bool
}

// SetWorldServerStatusParams specifies inputs for an MFA-verified SYSTEM_ADMIN
// transition between ONLINE, DRAINING, and MAINTENANCE (ADR-0002, ADR-0016).
type SetWorldServerStatusParams struct {
	// BuildOutbox constructs the transactional encrypted outbox event whenever
	// Status transitions.
	BuildOutbox func(prevStatus domain.WorldServerStatus, updated domain.WorldServer) (domain.OutboxEvent, error)

	// UpdatedAt records the UTC transition timestamp.
	UpdatedAt time.Time

	// TargetStatus selects ONLINE, DRAINING, or MAINTENANCE.
	TargetStatus domain.WorldServerStatus

	// WorldServerID identifies the target World Chat Server.
	WorldServerID uuid.UUID
}

// WorldServerRepository persists and queries chat.world_servers and their
// bound GLOBAL chat.channels rows under least-privilege chat_world_registry_app
// permissions (ADR-0002, ADR-0017).
type WorldServerRepository struct {
	db     txBeginner
	outbox *OutboxStore
}

// NewWorldServerRepository constructs a [WorldServerRepository]. Passing a nil
// outbox is valid strictly during `chat-world-registry bootstrap` seeding.
func NewWorldServerRepository(pool *pgxpool.Pool, outbox *OutboxStore) (*WorldServerRepository, error) {
	if pool == nil {
		return nil, fmt.Errorf("%w: postgres pool is nil", domain.ErrInvalidArgument)
	}
	return newWorldServerRepository(pool, outbox)
}

func newWorldServerRepository(db txBeginner, outbox *OutboxStore) (*WorldServerRepository, error) {
	if db == nil {
		return nil, fmt.Errorf("%w: database handle is nil", domain.ErrInvalidArgument)
	}
	return &WorldServerRepository{
		db:     db,
		outbox: outbox,
	}, nil
}

// SeedStarterWorldServer idempotently inserts one starter World Chat Server
// (`ON CONFLICT (slug) DO NOTHING`) and ensures its single bound GLOBAL
// channel exists in chat.channels (`ON CONFLICT DO NOTHING`).
func (r *WorldServerRepository) SeedStarterWorldServer(
	ctx context.Context,
	params SeedWorldServerParams,
) (domain.WorldServer, bool, error) {
	if err := validateSeedParams(params); err != nil {
		return domain.WorldServer{}, false, err
	}

	var (
		seeded  domain.WorldServer
		created bool
	)

	txErr := withTx(ctx, r.db, pgx.ReadCommitted, func(txCtx context.Context, tx pgx.Tx) error {
		const insertServerSQL = `
			INSERT INTO chat.world_servers (
				slug, display_name, region, language, category, status, max_capacity, active_occupancy
			)
			VALUES ($1, $2, $3, $4, $5, $6, $7, 0)
			ON CONFLICT (slug) DO NOTHING
			RETURNING id
		`
		var serverID uuid.UUID
		err := tx.QueryRow(
			txCtx,
			insertServerSQL,
			params.Slug,
			params.DisplayName,
			params.Region,
			params.Language,
			params.Category.String(),
			params.Status.String(),
			params.MaxCapacity,
		).Scan(&serverID)
		switch {
		case err == nil:
			created = true
		case errors.Is(err, pgx.ErrNoRows):
			const lookupServerIDSQL = `SELECT id FROM chat.world_servers WHERE slug = $1`
			if selErr := tx.QueryRow(txCtx, lookupServerIDSQL, params.Slug).Scan(&serverID); selErr != nil {
				return fmt.Errorf("lookup existing world server %q: %w", params.Slug, mapPGError(selErr))
			}
		default:
			return fmt.Errorf("seed world server %q: %w", params.Slug, mapPGError(err))
		}

		const insertGlobalChannelSQL = `
			INSERT INTO chat.channels (channel_type, world_server_id)
			VALUES ('GLOBAL', $1)
			ON CONFLICT (world_server_id) WHERE channel_type = 'GLOBAL' DO NOTHING
		`
		if _, chanErr := tx.Exec(txCtx, insertGlobalChannelSQL, serverID); chanErr != nil {
			return fmt.Errorf("seed GLOBAL channel for world server %q: %w", params.Slug, mapPGError(chanErr))
		}

		loaded, loadErr := getWorldServerByID(txCtx, tx, serverID)
		if loadErr != nil {
			return loadErr
		}
		seeded = loaded
		return nil
	})
	if txErr != nil {
		return domain.WorldServer{}, false, txErr
	}
	return seeded, created, nil
}

// ListWorldServers returns keyset-paginated [domain.WorldServer] records
// matching filter ordered by UUIDv7 id ascending.
func (r *WorldServerRepository) ListWorldServers(
	ctx context.Context,
	filter domain.ListWorldServersFilter,
) (ListWorldServersPage, error) {
	if r == nil || r.db == nil {
		return ListWorldServersPage{}, fmt.Errorf("%w: world server repository is not initialized", domain.ErrFailedPrecondition)
	}
	if filter.Limit < 1 || filter.Limit > 100 {
		return ListWorldServersPage{}, fmt.Errorf("%w: page limit must be in [1, 100] (got %d)", domain.ErrInvalidArgument, filter.Limit)
	}

	var (
		clauses []string
		args    []any
	)
	appendArg := func(v any) int {
		args = append(args, v)
		return len(args)
	}

	if filter.Language != "" {
		clauses = append(clauses, fmt.Sprintf("ws.language = $%d", appendArg(filter.Language)))
	}
	if filter.Region != "" {
		clauses = append(clauses, fmt.Sprintf("ws.region = $%d", appendArg(filter.Region)))
	}
	if filter.Category != nil {
		clauses = append(clauses, fmt.Sprintf("ws.category = $%d", appendArg(filter.Category.String())))
	}
	if filter.ExcludeUnavailable {
		clauses = append(clauses, "ws.status IN ('ONLINE', 'HIGH_LOAD') AND ws.active_occupancy < ws.max_capacity")
	}
	if filter.AfterID != nil {
		clauses = append(clauses, fmt.Sprintf("ws.id > $%d", appendArg(*filter.AfterID)))
	}

	whereClause := ""
	if len(clauses) > 0 {
		whereClause = "WHERE " + strings.Join(clauses, " AND ")
	}
	limitParam := appendArg(filter.Limit + 1)

	querySQL := fmt.Sprintf(`
		SELECT
			ws.id, ws.slug, ws.display_name, ws.region, ws.language, ws.category,
			ws.status, ws.max_capacity, ws.active_occupancy, ws.population_band,
			ch.id, ws.created_at, ws.updated_at
		FROM chat.world_servers AS ws
		LEFT JOIN chat.channels AS ch
			ON ch.world_server_id = ws.id AND ch.channel_type = 'GLOBAL'
		%s
		ORDER BY ws.id ASC
		LIMIT $%d
	`, whereClause, limitParam)

	rows, err := r.db.Query(ctx, querySQL, args...)
	if err != nil {
		return ListWorldServersPage{}, fmt.Errorf("list chat.world_servers: %w", mapPGError(err))
	}
	defer rows.Close()

	servers := make([]domain.WorldServer, 0, filter.Limit+1)
	for rows.Next() {
		srv, scanErr := scanWorldServer(rows)
		if scanErr != nil {
			return ListWorldServersPage{}, fmt.Errorf("scan chat.world_servers row: %w", scanErr)
		}
		servers = append(servers, srv)
	}
	if rowsErr := rows.Err(); rowsErr != nil {
		return ListWorldServersPage{}, fmt.Errorf("iterate chat.world_servers: %w", rowsErr)
	}

	page := ListWorldServersPage{}
	if len(servers) > filter.Limit {
		page.HasMore = true
		servers = servers[:filter.Limit]
		page.NextCursor = servers[len(servers)-1].ID.String()
	}
	page.Servers = servers
	return page, nil
}

// ListEligibleWorldServers returns all open World Chat Servers (excluding
// MAINTENANCE, DRAINING, FULL, and over-capacity realms) for load-balanced
// selection by RecommendWorldServer.
func (r *WorldServerRepository) ListEligibleWorldServers(ctx context.Context) ([]domain.WorldServer, error) {
	if r == nil || r.db == nil {
		return nil, fmt.Errorf("%w: world server repository is not initialized", domain.ErrFailedPrecondition)
	}

	const selectEligibleSQL = `
		SELECT
			ws.id, ws.slug, ws.display_name, ws.region, ws.language, ws.category,
			ws.status, ws.max_capacity, ws.active_occupancy, ws.population_band,
			ch.id, ws.created_at, ws.updated_at
		FROM chat.world_servers AS ws
		LEFT JOIN chat.channels AS ch
			ON ch.world_server_id = ws.id AND ch.channel_type = 'GLOBAL'
		WHERE ws.status IN ('ONLINE', 'HIGH_LOAD')
			AND ws.active_occupancy < ws.max_capacity
		ORDER BY ws.id ASC
	`
	rows, err := r.db.Query(ctx, selectEligibleSQL)
	if err != nil {
		return nil, fmt.Errorf("query eligible world servers: %w", mapPGError(err))
	}
	defer rows.Close()

	var eligible []domain.WorldServer
	for rows.Next() {
		srv, scanErr := scanWorldServer(rows)
		if scanErr != nil {
			return nil, fmt.Errorf("scan eligible world server: %w", scanErr)
		}
		eligible = append(eligible, srv)
	}
	if rowsErr := rows.Err(); rowsErr != nil {
		return nil, fmt.Errorf("iterate eligible world servers: %w", rowsErr)
	}
	return eligible, nil
}

// GetWorldServerByID fetches one [domain.WorldServer] and its bound GLOBAL
// channel ID by UUIDv7 identifier.
func (r *WorldServerRepository) GetWorldServerByID(ctx context.Context, id uuid.UUID) (domain.WorldServer, error) {
	if r == nil || r.db == nil {
		return domain.WorldServer{}, fmt.Errorf("%w: world server repository is not initialized", domain.ErrFailedPrecondition)
	}
	if id.IsNil() {
		return domain.WorldServer{}, fmt.Errorf("%w: world_server_id must not be nil", domain.ErrInvalidArgument)
	}
	return getWorldServerByID(ctx, r.db, id)
}

// GetWorldServerBySlug fetches one [domain.WorldServer] and its bound GLOBAL
// channel ID by normalized machine slug.
func (r *WorldServerRepository) GetWorldServerBySlug(ctx context.Context, slug string) (domain.WorldServer, error) {
	if r == nil || r.db == nil {
		return domain.WorldServer{}, fmt.Errorf("%w: world server repository is not initialized", domain.ErrFailedPrecondition)
	}
	normSlug, err := domain.ValidateSlug(slug)
	if err != nil {
		return domain.WorldServer{}, err
	}

	const selectBySlugSQL = `
		SELECT
			ws.id, ws.slug, ws.display_name, ws.region, ws.language, ws.category,
			ws.status, ws.max_capacity, ws.active_occupancy, ws.population_band,
			ch.id, ws.created_at, ws.updated_at
		FROM chat.world_servers AS ws
		LEFT JOIN chat.channels AS ch
			ON ch.world_server_id = ws.id AND ch.channel_type = 'GLOBAL'
		WHERE ws.slug = $1
	`
	srv, err := scanWorldServer(r.db.QueryRow(ctx, selectBySlugSQL, normSlug))
	if err != nil {
		return domain.WorldServer{}, mapPGError(err)
	}
	return srv, nil
}

// UpdateWorldServerOccupancy locks the target World Chat Server row with
// SELECT ... FOR UPDATE, applies the absolute count or signed delta, derives
// the updated status and [domain.PopulationBand], and enqueues
// chat.world_server.status_changed atomically when either transitions.
func (r *WorldServerRepository) UpdateWorldServerOccupancy(
	ctx context.Context,
	params UpdateOccupancyParams,
) (UpdateOccupancyResult, error) {
	if r == nil || r.db == nil {
		return UpdateOccupancyResult{}, fmt.Errorf("%w: world server repository is not initialized", domain.ErrFailedPrecondition)
	}
	if params.WorldServerID.IsNil() {
		return UpdateOccupancyResult{}, fmt.Errorf("%w: world_server_id must not be nil", domain.ErrInvalidArgument)
	}

	nowUTC := params.UpdatedAt.UTC()
	if nowUTC.IsZero() {
		nowUTC = time.Now().UTC()
	}

	var result UpdateOccupancyResult
	txErr := withTx(ctx, r.db, pgx.ReadCommitted, func(txCtx context.Context, tx pgx.Tx) error {
		locked, err := lockWorldServerRow(txCtx, tx, params.WorldServerID)
		if err != nil {
			return err
		}

		nextOccupancy := domain.ResolveNextOccupancy(locked.ActiveOccupancy, params.AbsoluteOccupancy, params.OccupancyDelta)
		nextStatus, nextBand := domain.ComputeOccupancyTransition(locked.Status, nextOccupancy, locked.MaxCapacity)
		statusChanged := nextStatus != locked.Status || nextBand != locked.PopulationBand

		const updateOccupancySQL = `
			UPDATE chat.world_servers
			SET status = $2, active_occupancy = $3, updated_at = $4
			WHERE id = $1
			RETURNING
				id, slug, display_name, region, language, category,
				status, max_capacity, active_occupancy, population_band,
				created_at, updated_at
		`
		updated, err := scanLockedWorldServer(tx.QueryRow(txCtx, updateOccupancySQL, params.WorldServerID, nextStatus.String(), nextOccupancy, nowUTC))
		if err != nil {
			return fmt.Errorf("update world server occupancy: %w", mapPGError(err))
		}
		if finErr := r.finalizeWorldServerOutboxTx(txCtx, tx, params.WorldServerID, locked.Status, &updated, statusChanged, params.BuildOutbox); finErr != nil {
			return finErr
		}

		result = UpdateOccupancyResult{
			Server:        updated,
			StatusChanged: statusChanged,
		}
		return nil
	})
	if txErr != nil {
		return UpdateOccupancyResult{}, txErr
	}
	return result, nil
}

// SetWorldServerStatus locks the target World Chat Server row with
// SELECT ... FOR UPDATE, applies an authorized SYSTEM_ADMIN transition to
// ONLINE, DRAINING, or MAINTENANCE, and atomically enqueues
// chat.world_server.status_changed when the status changes.
func (r *WorldServerRepository) SetWorldServerStatus(
	ctx context.Context,
	params SetWorldServerStatusParams,
) (domain.WorldServer, bool, error) {
	if r == nil || r.db == nil {
		return domain.WorldServer{}, false, fmt.Errorf("%w: world server repository is not initialized", domain.ErrFailedPrecondition)
	}
	if params.WorldServerID.IsNil() {
		return domain.WorldServer{}, false, fmt.Errorf("%w: world_server_id must not be nil", domain.ErrInvalidArgument)
	}
	if !params.TargetStatus.IsOperatorSettable() {
		return domain.WorldServer{}, false, fmt.Errorf("%w: target_status must be ONLINE, DRAINING, or MAINTENANCE", domain.ErrInvalidArgument)
	}

	nowUTC := params.UpdatedAt.UTC()
	if nowUTC.IsZero() {
		nowUTC = time.Now().UTC()
	}

	var (
		updated       domain.WorldServer
		statusChanged bool
	)

	txErr := withTx(ctx, r.db, pgx.ReadCommitted, func(txCtx context.Context, tx pgx.Tx) error {
		locked, err := lockWorldServerRow(txCtx, tx, params.WorldServerID)
		if err != nil {
			return err
		}

		effectiveStatus := params.TargetStatus
		if effectiveStatus == domain.WorldServerStatusOnline {
			effectiveStatus = domain.DeriveOperationalStatus(locked.ActiveOccupancy, locked.MaxCapacity)
		}
		statusChanged = effectiveStatus != locked.Status

		const updateStatusSQL = `
			UPDATE chat.world_servers
			SET status = $2, updated_at = $3
			WHERE id = $1
			RETURNING
				id, slug, display_name, region, language, category,
				status, max_capacity, active_occupancy, population_band,
				created_at, updated_at
		`
		saved, err := scanLockedWorldServer(tx.QueryRow(txCtx, updateStatusSQL, params.WorldServerID, effectiveStatus.String(), nowUTC))
		if err != nil {
			return fmt.Errorf("update world server status: %w", mapPGError(err))
		}
		if finErr := r.finalizeWorldServerOutboxTx(txCtx, tx, params.WorldServerID, locked.Status, &saved, statusChanged, params.BuildOutbox); finErr != nil {
			return finErr
		}

		updated = saved
		return nil
	})
	if txErr != nil {
		return domain.WorldServer{}, false, txErr
	}
	return updated, statusChanged, nil
}

func (r *WorldServerRepository) finalizeWorldServerOutboxTx(
	ctx context.Context,
	tx pgx.Tx,
	worldServerID uuid.UUID,
	prevStatus domain.WorldServerStatus,
	saved *domain.WorldServer,
	statusChanged bool,
	buildOutbox func(prevStatus domain.WorldServerStatus, updated domain.WorldServer) (domain.OutboxEvent, error),
) error {
	chID, err := lookupGlobalChannelID(ctx, tx, worldServerID)
	if err != nil {
		return err
	}
	saved.GlobalChannelID = chID

	if !statusChanged || buildOutbox == nil || r.outbox == nil {
		return nil
	}
	ev, evErr := buildOutbox(prevStatus, *saved)
	if evErr != nil {
		return evErr
	}
	if _, enqErr := r.outbox.enqueue(ctx, tx, ev); enqErr != nil {
		return enqErr
	}
	return nil
}

func validateSeedParams(params SeedWorldServerParams) error {
	if _, err := domain.ValidateSlug(params.Slug); err != nil {
		return err
	}
	if _, err := domain.ValidateDisplayName(params.DisplayName); err != nil {
		return err
	}
	if _, err := domain.NormalizeRegion(params.Region); err != nil || params.Region == "" {
		return fmt.Errorf("%w: seed region must be non-empty", domain.ErrInvalidArgument)
	}
	if _, err := domain.NormalizeLanguage(params.Language); err != nil || params.Language == "" {
		return fmt.Errorf("%w: seed language must be non-empty", domain.ErrInvalidArgument)
	}
	if !params.Category.IsValid() {
		return fmt.Errorf("%w: invalid seed category %q", domain.ErrInvalidArgument, params.Category)
	}
	if !params.Status.IsValid() {
		return fmt.Errorf("%w: invalid seed status %q", domain.ErrInvalidArgument, params.Status)
	}
	if params.MaxCapacity <= 0 {
		return fmt.Errorf("%w: seed max_capacity must be > 0", domain.ErrInvalidArgument)
	}
	return nil
}

func getWorldServerByID(ctx context.Context, db DBTX, id uuid.UUID) (domain.WorldServer, error) {
	const selectByIDSQL = `
		SELECT
			ws.id, ws.slug, ws.display_name, ws.region, ws.language, ws.category,
			ws.status, ws.max_capacity, ws.active_occupancy, ws.population_band,
			ch.id, ws.created_at, ws.updated_at
		FROM chat.world_servers AS ws
		LEFT JOIN chat.channels AS ch
			ON ch.world_server_id = ws.id AND ch.channel_type = 'GLOBAL'
		WHERE ws.id = $1
	`
	srv, err := scanWorldServer(db.QueryRow(ctx, selectByIDSQL, id))
	if err != nil {
		return domain.WorldServer{}, mapPGError(err)
	}
	return srv, nil
}

func lockWorldServerRow(ctx context.Context, tx pgx.Tx, id uuid.UUID) (domain.WorldServer, error) {
	const lockSQL = `
		SELECT
			id, slug, display_name, region, language, category,
			status, max_capacity, active_occupancy, population_band,
			created_at, updated_at
		FROM chat.world_servers
		WHERE id = $1
		FOR UPDATE
	`
	srv, err := scanLockedWorldServer(tx.QueryRow(ctx, lockSQL, id))
	if err != nil {
		return domain.WorldServer{}, mapPGError(err)
	}
	return srv, nil
}

func lookupGlobalChannelID(ctx context.Context, db DBTX, worldServerID uuid.UUID) (*uuid.UUID, error) {
	const lookupSQL = `
		SELECT id
		FROM chat.channels
		WHERE world_server_id = $1 AND channel_type = 'GLOBAL'
		LIMIT 1
	`
	var chanID uuid.UUID
	err := db.QueryRow(ctx, lookupSQL, worldServerID).Scan(&chanID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("lookup GLOBAL channel for world server %s: %w", worldServerID, mapPGError(err))
	}
	return &chanID, nil
}

func scanWorldServer(row pgx.Row) (domain.WorldServer, error) {
	var (
		srv        domain.WorldServer
		rawCat     string
		rawStatus  string
		rawBand    string
		globalChan uuid.NullUUID
	)
	if err := row.Scan(
		&srv.ID,
		&srv.Slug,
		&srv.DisplayName,
		&srv.Region,
		&srv.Language,
		&rawCat,
		&rawStatus,
		&srv.MaxCapacity,
		&srv.ActiveOccupancy,
		&rawBand,
		&globalChan,
		&srv.CreatedAt,
		&srv.UpdatedAt,
	); err != nil {
		return domain.WorldServer{}, err
	}
	if err := finalizeScannedWorldServer(&srv, rawCat, rawStatus, rawBand, globalChan); err != nil {
		return domain.WorldServer{}, err
	}
	return srv, nil
}

func scanLockedWorldServer(row pgx.Row) (domain.WorldServer, error) {
	var (
		srv       domain.WorldServer
		rawCat    string
		rawStatus string
		rawBand   string
	)
	if err := row.Scan(
		&srv.ID,
		&srv.Slug,
		&srv.DisplayName,
		&srv.Region,
		&srv.Language,
		&rawCat,
		&rawStatus,
		&srv.MaxCapacity,
		&srv.ActiveOccupancy,
		&rawBand,
		&srv.CreatedAt,
		&srv.UpdatedAt,
	); err != nil {
		return domain.WorldServer{}, err
	}
	if err := finalizeScannedWorldServer(&srv, rawCat, rawStatus, rawBand, uuid.NullUUID{}); err != nil {
		return domain.WorldServer{}, err
	}
	return srv, nil
}

func finalizeScannedWorldServer(
	srv *domain.WorldServer,
	rawCat string,
	rawStatus string,
	rawBand string,
	globalChan uuid.NullUUID,
) error {
	cat, err := domain.ParseWorldServerCategory(rawCat)
	if err != nil {
		return err
	}
	st, err := domain.ParseWorldServerStatus(rawStatus)
	if err != nil {
		return err
	}
	band, err := domain.ParsePopulationBand(rawBand)
	if err != nil {
		return err
	}
	srv.Category = cat
	srv.Status = st
	srv.PopulationBand = band
	srv.CreatedAt = srv.CreatedAt.UTC()
	srv.UpdatedAt = srv.UpdatedAt.UTC()
	if globalChan.Valid {
		chID := globalChan.UUID
		srv.GlobalChannelID = &chID
	}
	return nil
}
