// SPDX-License-Identifier: BSD-3-Clause

package repository

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ladrost/princesspink/libs/crypto"
	"github.com/ladrost/princesspink/libs/uuid"
	"github.com/ladrost/princesspink/services/user-admin/internal/domain"
)

const (
	outboxTableName  = "outbox_events"
	outboxPayloadCol = "payload_enc"
)

// OutboxStore persists encrypted transactional outbox events inside caller
// transactions and claims/decrypts unpublished rows using PostgreSQL
// FOR UPDATE SKIP LOCKED for safe multi-replica relay (ADR-0005, ADR-0024).
type OutboxStore struct {
	pool    txBeginner
	keyRing *crypto.KeyRing
}

// NewOutboxStore constructs an [OutboxStore] backed by pool and keyRing.
func NewOutboxStore(pool *pgxpool.Pool, keyRing *crypto.KeyRing) (*OutboxStore, error) {
	if pool == nil {
		return nil, fmt.Errorf("%w: postgres pool must not be nil", domain.ErrInvalidArgument)
	}
	return newOutboxStore(pool, keyRing)
}

func newOutboxStore(pool txBeginner, keyRing *crypto.KeyRing) (*OutboxStore, error) {
	if pool == nil {
		return nil, fmt.Errorf("%w: postgres pool must not be nil", domain.ErrInvalidArgument)
	}
	if keyRing == nil {
		return nil, fmt.Errorf("%w: key ring must not be nil", domain.ErrInvalidArgument)
	}
	return &OutboxStore{
		pool:    pool,
		keyRing: keyRing,
	}, nil
}

// Enqueue seals event.Payload with row-bound ppenc1 AEAD and inserts the row
// into user_admin.outbox_events inside db (typically the caller's [pgx.Tx]).
func (s *OutboxStore) Enqueue(ctx context.Context, db DBTX, event domain.OutboxEvent) (uuid.UUID, error) {
	if s == nil || s.keyRing == nil {
		return uuid.Nil, fmt.Errorf("%w: outbox store is not initialized", domain.ErrFailedPrecondition)
	}
	if db == nil {
		return uuid.Nil, fmt.Errorf("%w: database handle is nil", domain.ErrInvalidArgument)
	}
	if err := event.Validate(); err != nil {
		return uuid.Nil, err
	}

	eventID := event.ID
	if eventID.IsNil() {
		var err error
		eventID, err = uuid.NewV7()
		if err != nil {
			return uuid.Nil, fmt.Errorf("generate outbox_events uuidv7: %w", err)
		}
	}

	aad := crypto.ColumnAAD(schemaName, outboxTableName, outboxPayloadCol, eventID.String())
	payloadEnc, err := s.keyRing.Seal(ctx, aad, event.Payload)
	if err != nil {
		return uuid.Nil, fmt.Errorf("seal outbox payload_enc: %w", err)
	}

	headers := event.Headers
	if headers == nil {
		headers = map[string]string{}
	}
	headersJSON, err := json.Marshal(headers)
	if err != nil {
		return uuid.Nil, fmt.Errorf("marshal outbox headers: %w", err)
	}

	const insertOutboxSQL = `
		INSERT INTO user_admin.outbox_events (id, subject, payload_enc, headers)
		VALUES ($1, $2, $3, $4)
	`
	if _, err := db.Exec(ctx, insertOutboxSQL, eventID, strings.TrimSpace(event.Subject), payloadEnc, headersJSON); err != nil {
		return uuid.Nil, fmt.Errorf("insert user_admin.outbox_events: %w", MapPGError(err))
	}
	return eventID, nil
}

// RelayBatch claims up to limit unpublished rows from user_admin.outbox_events
// using FOR UPDATE SKIP LOCKED inside a short transaction, decrypts each
// payload_enc via row-bound ppenc1 AEAD, invokes publishFn for each event, and
// marks every successfully published event with published_at = now().
//
// If publishFn fails partway through a batch, all events acknowledged before
// the failure are still marked published and committed so successful deliveries
// are not needlessly replayed, while the failed event and remaining events stay
// unpublished for retry on the next poll cycle.
func (s *OutboxStore) RelayBatch(
	ctx context.Context,
	limit int,
	publishFn func(ctx context.Context, event domain.OutboxEvent) error,
) (int, error) {
	if s == nil || s.pool == nil || s.keyRing == nil {
		return 0, fmt.Errorf("%w: outbox store is not initialized", domain.ErrFailedPrecondition)
	}
	if limit < 1 {
		return 0, fmt.Errorf("%w: outbox batch limit must be >= 1 (got %d)", domain.ErrInvalidArgument, limit)
	}
	if publishFn == nil {
		return 0, fmt.Errorf("%w: publish callback must not be nil", domain.ErrInvalidArgument)
	}

	var (
		publishedCount int
		publishErr     error
	)

	txErr := withTx(ctx, s.pool, pgx.ReadCommitted, func(txCtx context.Context, tx pgx.Tx) error {
		const claimSQL = `
			SELECT id, subject, payload_enc, headers, created_at
			FROM user_admin.outbox_events
			WHERE published_at IS NULL
			ORDER BY created_at ASC, id ASC
			LIMIT $1
			FOR UPDATE SKIP LOCKED
		`
		rows, err := tx.Query(txCtx, claimSQL, limit)
		if err != nil {
			return fmt.Errorf("claim pending outbox events: %w", MapPGError(err))
		}

		type pendingRow struct {
			id         uuid.UUID
			subject    string
			payloadEnc []byte
			headersRaw []byte
			createdAt  time.Time
		}

		var claimed []pendingRow
		for rows.Next() {
			var row pendingRow
			if scanErr := rows.Scan(&row.id, &row.subject, &row.payloadEnc, &row.headersRaw, &row.createdAt); scanErr != nil {
				rows.Close()
				return fmt.Errorf("scan outbox event row: %w", scanErr)
			}
			claimed = append(claimed, row)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return fmt.Errorf("iterate outbox event rows: %w", err)
		}
		rows.Close()

		if len(claimed) == 0 {
			return nil
		}

		publishedIDs := make([]uuid.UUID, 0, len(claimed))
		for _, row := range claimed {
			aad := crypto.ColumnAAD(schemaName, outboxTableName, outboxPayloadCol, row.id.String())
			payload, openErr := s.keyRing.Open(txCtx, aad, row.payloadEnc)
			if openErr != nil {
				publishErr = fmt.Errorf("decrypt outbox event %s payload_enc: %w", row.id, openErr)
				break
			}

			var headers map[string]string
			if len(row.headersRaw) > 0 {
				if unmarshalErr := json.Unmarshal(row.headersRaw, &headers); unmarshalErr != nil {
					publishErr = fmt.Errorf("unmarshal outbox event %s headers: %w", row.id, unmarshalErr)
					break
				}
			}

			event := domain.OutboxEvent{
				ID:        row.id,
				Subject:   row.subject,
				Payload:   payload,
				Headers:   headers,
				CreatedAt: row.createdAt,
			}
			if err := publishFn(txCtx, event); err != nil {
				publishErr = fmt.Errorf("publish outbox event %s (%s): %w", row.id, row.subject, err)
				break
			}
			publishedIDs = append(publishedIDs, row.id)
		}

		if len(publishedIDs) > 0 {
			const markPublishedSQL = `
				UPDATE user_admin.outbox_events
				SET published_at = now()
				WHERE id = ANY($1)
			`
			if _, err := tx.Exec(txCtx, markPublishedSQL, publishedIDs); err != nil {
				return fmt.Errorf("mark outbox events published: %w", MapPGError(err))
			}
			publishedCount = len(publishedIDs)
		}

		// Commit any published IDs even if a later row in the batch failed so
		// already-published messages do not lose their published_at watermark.
		return nil
	})
	if txErr != nil {
		return 0, txErr
	}
	return publishedCount, publishErr
}
