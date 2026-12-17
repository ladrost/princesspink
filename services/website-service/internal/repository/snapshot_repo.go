// SPDX-License-Identifier: BSD-3-Clause

package repository

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ladrost/princesspink/libs/crypto"
	"github.com/ladrost/princesspink/libs/uuid"
	"github.com/ladrost/princesspink/services/website-service/internal/domain"
)

const (
	snapshotsTableName = "service_result_snapshots"
	snapshotPayloadCol = "payload_enc"
)

// UpsertSnapshotParams carries validated inputs for inserting or updating a
// buffered /portal/* service-result snapshot and its required role allow-list.
type UpsertSnapshotParams struct {
	// BuildOutbox optionally constructs an outbox event inserted atomically.
	BuildOutbox func(snapshot domain.PortalWidgetSnapshot) (domain.OutboxEvent, error)

	// SourceService names the originating PrincessPink microservice.
	SourceService string

	// ContentSHA384 is the 96-character lowercase hex SHA-384 digest of PayloadJSON.
	ContentSHA384 string

	// ServiceVersion stamps the originating service SemVer.
	ServiceVersion string

	// WidgetKey identifies the closed portal widget slot.
	WidgetKey domain.PortalWidgetKey

	// PayloadJSON carries canonicalized sanitized JSON bytes.
	PayloadJSON []byte

	// RequiredRoles lists deduplicated roles permitted to read the snapshot.
	RequiredRoles []domain.Role

	// RefreshedAt is the UTC timestamp of this refresh.
	RefreshedAt time.Time

	// ExpiresAt is the UTC freshness expiration timestamp.
	ExpiresAt time.Time
}

// SnapshotRepository manages encrypted buffered /portal/* snapshots in
// website.service_result_snapshots and website.snapshot_required_roles.
type SnapshotRepository struct {
	pool    txBeginner
	keyRing *crypto.KeyRing
	outbox  *OutboxStore
}

// NewSnapshotRepository constructs a [SnapshotRepository].
func NewSnapshotRepository(pool *pgxpool.Pool, keyRing *crypto.KeyRing, outbox *OutboxStore) (*SnapshotRepository, error) {
	if pool == nil {
		return nil, fmt.Errorf("%w: postgres pool must not be nil", domain.ErrInvalidArgument)
	}
	return newSnapshotRepository(pool, keyRing, outbox)
}

func newSnapshotRepository(db txBeginner, keyRing *crypto.KeyRing, outbox *OutboxStore) (*SnapshotRepository, error) {
	if db == nil {
		return nil, fmt.Errorf("%w: postgres pool must not be nil", domain.ErrInvalidArgument)
	}
	if keyRing == nil {
		return nil, fmt.Errorf("%w: key ring must not be nil", domain.ErrInvalidArgument)
	}
	return &SnapshotRepository{
		pool:    db,
		keyRing: keyRing,
		outbox:  outbox,
	}, nil
}

// GetByWidgetKey loads and decrypts the buffered snapshot for widgetKey,
// setting IsStale relative to nowUTC. Returns [domain.ErrNotFound] when no
// snapshot has been populated yet.
func (r *SnapshotRepository) GetByWidgetKey(
	ctx context.Context,
	widgetKey domain.PortalWidgetKey,
	nowUTC time.Time,
) (domain.PortalWidgetSnapshot, error) {
	if r == nil || r.pool == nil || r.keyRing == nil {
		return domain.PortalWidgetSnapshot{}, fmt.Errorf("%w: snapshot repository is not initialized", domain.ErrFailedPrecondition)
	}
	if !widgetKey.IsValid() {
		return domain.PortalWidgetSnapshot{}, fmt.Errorf("%w: invalid portal widget key", domain.ErrInvalidArgument)
	}

	const querySQL = `
		SELECT id, widget_key, source_service, payload_enc, content_sha384, refreshed_at, expires_at, service_version
		FROM website.service_result_snapshots
		WHERE widget_key = $1
	`
	var (
		snap       domain.PortalWidgetSnapshot
		rawKey     string
		payloadEnc []byte
	)
	if err := r.pool.QueryRow(ctx, querySQL, widgetKey.String()).Scan(
		&snap.ID,
		&rawKey,
		&snap.SourceService,
		&payloadEnc,
		&snap.ContentSHA384,
		&snap.RefreshedAt,
		&snap.ExpiresAt,
		&snap.ServiceVersion,
	); err != nil {
		return domain.PortalWidgetSnapshot{}, mapPGError(err)
	}

	parsedKey, err := domain.ParsePortalWidgetKey(rawKey)
	if err != nil {
		return domain.PortalWidgetSnapshot{}, err
	}
	snap.WidgetKey = parsedKey

	aad := crypto.ColumnAAD(schemaName, snapshotsTableName, snapshotPayloadCol, snap.ID.String())
	plainPayload, err := r.keyRing.Open(ctx, aad, payloadEnc)
	if err != nil {
		return domain.PortalWidgetSnapshot{}, fmt.Errorf("open snapshot payload_enc for %s: %w", snap.WidgetKey, err)
	}
	snap.PayloadJSON = plainPayload
	snap.IsStale = !nowUTC.Before(snap.ExpiresAt)

	roles, err := loadSnapshotRoles(ctx, r.pool, snap.ID)
	if err != nil {
		return domain.PortalWidgetSnapshot{}, err
	}
	snap.RequiredRoles = roles
	return snap, nil
}

// Upsert atomically inserts or updates a buffered portal widget snapshot while
// preserving the row's existing UUIDv7 when present so row-bound ppenc1 AAD
// stays bound to the immutable primary key.
func (r *SnapshotRepository) Upsert(ctx context.Context, params UpsertSnapshotParams) (domain.PortalWidgetSnapshot, error) {
	if r == nil || r.pool == nil || r.keyRing == nil {
		return domain.PortalWidgetSnapshot{}, fmt.Errorf("%w: snapshot repository is not initialized", domain.ErrFailedPrecondition)
	}

	var outSnap domain.PortalWidgetSnapshot
	err := withTx(ctx, r.pool, pgx.ReadCommitted, func(txCtx context.Context, tx pgx.Tx) error {
		var snapshotID uuid.UUID
		err := tx.QueryRow(
			txCtx,
			`SELECT id FROM website.service_result_snapshots WHERE widget_key = $1 FOR UPDATE`,
			params.WidgetKey.String(),
		).Scan(&snapshotID)
		exists := true
		if err != nil {
			mapped := mapPGError(err)
			if !errors.Is(mapped, domain.ErrNotFound) {
				return mapped
			}
			exists = false
			var idErr error
			snapshotID, idErr = uuid.NewV7()
			if idErr != nil {
				return fmt.Errorf("generate snapshot uuidv7: %w", idErr)
			}
		}

		aad := crypto.ColumnAAD(schemaName, snapshotsTableName, snapshotPayloadCol, snapshotID.String())
		payloadEnc, sealErr := r.keyRing.Seal(txCtx, aad, params.PayloadJSON)
		if sealErr != nil {
			return fmt.Errorf("seal snapshot payload_enc: %w", sealErr)
		}

		if exists {
			const updSQL = `
				UPDATE website.service_result_snapshots
				SET source_service  = $2,
				    payload_enc     = $3,
				    content_sha384  = $4,
				    refreshed_at    = $5,
				    expires_at      = $6,
				    service_version = $7
				WHERE id = $1
			`
			if _, updErr := tx.Exec(
				txCtx,
				updSQL,
				snapshotID,
				params.SourceService,
				payloadEnc,
				params.ContentSHA384,
				params.RefreshedAt.UTC(),
				params.ExpiresAt.UTC(),
				params.ServiceVersion,
			); updErr != nil {
				return fmt.Errorf("update website.service_result_snapshots: %w", mapPGError(updErr))
			}
		} else {
			const insSQL = `
				INSERT INTO website.service_result_snapshots (
					id, widget_key, source_service, payload_enc, content_sha384, refreshed_at, expires_at, service_version
				)
				VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
			`
			if _, insErr := tx.Exec(
				txCtx,
				insSQL,
				snapshotID,
				params.WidgetKey.String(),
				params.SourceService,
				payloadEnc,
				params.ContentSHA384,
				params.RefreshedAt.UTC(),
				params.ExpiresAt.UTC(),
				params.ServiceVersion,
			); insErr != nil {
				return fmt.Errorf("insert website.service_result_snapshots: %w", mapPGError(insErr))
			}
		}

		if _, delErr := tx.Exec(txCtx, `DELETE FROM website.snapshot_required_roles WHERE snapshot_id = $1`, snapshotID); delErr != nil {
			return fmt.Errorf("clear website.snapshot_required_roles: %w", mapPGError(delErr))
		}
		for _, role := range params.RequiredRoles {
			if _, roleErr := tx.Exec(
				txCtx,
				`INSERT INTO website.snapshot_required_roles (snapshot_id, role_code) VALUES ($1, $2)`,
				snapshotID,
				role.String(),
			); roleErr != nil {
				return fmt.Errorf("insert website.snapshot_required_roles: %w", mapPGError(roleErr))
			}
		}

		outSnap = domain.PortalWidgetSnapshot{
			ID:             snapshotID,
			WidgetKey:      params.WidgetKey,
			SourceService:  params.SourceService,
			PayloadJSON:    slices.Clone(params.PayloadJSON),
			ContentSHA384:  params.ContentSHA384,
			RequiredRoles:  append([]domain.Role(nil), params.RequiredRoles...),
			RefreshedAt:    params.RefreshedAt.UTC(),
			ExpiresAt:      params.ExpiresAt.UTC(),
			IsStale:        false,
			ServiceVersion: params.ServiceVersion,
		}

		if params.BuildOutbox != nil && r.outbox != nil {
			ev, buildErr := params.BuildOutbox(outSnap)
			if buildErr != nil {
				return buildErr
			}
			if _, enqErr := r.outbox.enqueue(txCtx, tx, ev); enqErr != nil {
				return enqErr
			}
		}
		return nil
	})
	if err != nil {
		return domain.PortalWidgetSnapshot{}, err
	}
	return outSnap, nil
}

func loadSnapshotRoles(ctx context.Context, db DBTX, snapshotID uuid.UUID) ([]domain.Role, error) {
	rows, err := db.Query(ctx, `SELECT role_code FROM website.snapshot_required_roles WHERE snapshot_id = $1 ORDER BY role_code ASC`, snapshotID)
	if err != nil {
		return nil, fmt.Errorf("query website.snapshot_required_roles: %w", mapPGError(err))
	}
	defer rows.Close()

	var roles []domain.Role
	for rows.Next() {
		var raw string
		if scanErr := rows.Scan(&raw); scanErr != nil {
			return nil, fmt.Errorf("scan snapshot_required_roles: %w", scanErr)
		}
		role, parseErr := domain.ParseRole(raw)
		if parseErr != nil {
			return nil, parseErr
		}
		roles = append(roles, role)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate snapshot_required_roles: %w", err)
	}
	return roles, nil
}
