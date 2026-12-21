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
	"github.com/ladrost/princesspink/services/character-registry/internal/domain"
)

const (
	outboxTableName  = "outbox_events"
	outboxPayloadCol = "payload_enc"
)

// OutboxStore persists encrypted transactional outbox events inside caller
// transactions and claims/decrypts unpublished rows using PostgreSQL
// FOR UPDATE SKIP LOCKED for safe multi-replica relay onto NATS JetStream
// stream SIMULATION_LIFECYCLE (ADR-0024).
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

func newOutboxStore(db txBeginner, keyRing *crypto.KeyRing) (*OutboxStore, error) {
	if db == nil {
		return nil, fmt.Errorf("%w: postgres pool must not be nil", domain.ErrInvalidArgument)
	}
	if keyRing == nil {
		return nil, fmt.Errorf("%w: key ring must not be nil", domain.ErrInvalidArgument)
	}
	return &OutboxStore{
		pool:    db,
		keyRing: keyRing,
	}, nil
}

func (s *OutboxStore) enqueue(ctx context.Context, db DBTX, event domain.OutboxEvent) (uuid.UUID, error) {
	if s == nil || s.keyRing == nil {
		return uuid.Nil, fmt.Errorf("%w: outbox store is not initialized", domain.ErrFailedPrecondition)
	}
	if err := validateOutboxWriteArgs(db, event); err != nil {
		return uuid.Nil, err
	}

	eventID, err := ensureEventUUIDv7(event.ID)
	if err != nil {
		return uuid.Nil, err
	}
	sealedPayload, headersRaw, err := s.sealOutboxFields(ctx, eventID, event)
	if err != nil {
		return uuid.Nil, err
	}

	const insertSQL = `
		INSERT INTO character_registry.outbox_events (id, subject, payload_enc, headers)
		VALUES ($1, $2, $3, $4)
	`
	if _, err := db.Exec(ctx, insertSQL, eventID, strings.TrimSpace(event.Subject), sealedPayload, headersRaw); err != nil {
		return uuid.Nil, fmt.Errorf("insert character_registry.outbox_events: %w", mapPGError(err))
	}
	return eventID, nil
}

func validateOutboxWriteArgs(db DBTX, event domain.OutboxEvent) error {
	if db == nil {
		return fmt.Errorf("%w: database handle is nil", domain.ErrInvalidArgument)
	}
	if strings.TrimSpace(event.Subject) == "" {
		return fmt.Errorf("%w: outbox subject must not be empty", domain.ErrInvalidArgument)
	}
	if len(event.Payload) == 0 {
		return fmt.Errorf("%w: outbox payload must not be empty", domain.ErrInvalidArgument)
	}
	return nil
}

func ensureEventUUIDv7(id uuid.UUID) (uuid.UUID, error) {
	if !id.IsNil() {
		return id, nil
	}
	generated, err := uuid.NewV7()
	if err != nil {
		return uuid.Nil, fmt.Errorf("generate character_registry.outbox_events uuidv7: %w", err)
	}
	return generated, nil
}

func (s *OutboxStore) sealOutboxFields(ctx context.Context, eventID uuid.UUID, event domain.OutboxEvent) ([]byte, []byte, error) {
	headersRaw := []byte("{}")
	if len(event.Headers) > 0 {
		encoded, err := json.Marshal(event.Headers)
		if err != nil {
			return nil, nil, fmt.Errorf("marshal outbox headers: %w", err)
		}
		headersRaw = encoded
	}
	aad := crypto.ColumnAAD(schemaName, outboxTableName, outboxPayloadCol, eventID.String())
	sealed, err := s.keyRing.Seal(ctx, aad, event.Payload)
	if err != nil {
		return nil, nil, fmt.Errorf("seal outbox payload_enc: %w", err)
	}
	return sealed, headersRaw, nil
}

type claimedOutboxRow struct {
	headersRaw []byte
	payloadEnc []byte
	subject    string
	createdAt  time.Time
	id         uuid.UUID
}

// RelayBatch claims up to limit unpublished rows from
// character_registry.outbox_events using FOR UPDATE SKIP LOCKED inside a short
// transaction, decrypts each payload_enc via row-bound ppenc1 AEAD, invokes
// publishFn for each event, and marks every successfully published event with
// published_at = now().
func (s *OutboxStore) RelayBatch(
	ctx context.Context,
	limit int,
	publishFn func(ctx context.Context, event domain.OutboxEvent) error,
) (int, error) {
	if s == nil || s.pool == nil || s.keyRing == nil {
		return 0, fmt.Errorf("%w: outbox store is not initialized", domain.ErrFailedPrecondition)
	}
	if limit < 1 || publishFn == nil {
		return 0, fmt.Errorf("%w: invalid relay batch parameters (limit=%d, hasPublish=%t)", domain.ErrInvalidArgument, limit, publishFn != nil)
	}

	var delivered int
	var deliveryErr error
	if txErr := withTx(ctx, s.pool, pgx.ReadCommitted, func(txCtx context.Context, tx pgx.Tx) error {
		rows, err := claimPendingOutboxBatch(txCtx, tx, limit)
		if err != nil || len(rows) == 0 {
			return err
		}
		sentIDs := make([]uuid.UUID, 0, len(rows))
		for _, row := range rows {
			if err := s.deliverSingleOutboxRow(txCtx, row, publishFn); err != nil {
				deliveryErr = err
				break
			}
			sentIDs = append(sentIDs, row.id)
		}
		if len(sentIDs) > 0 {
			if markErr := markOutboxEventsPublished(txCtx, tx, sentIDs); markErr != nil {
				return markErr
			}
		}
		delivered = len(sentIDs)
		return nil
	}); txErr != nil {
		return 0, txErr
	}
	return delivered, deliveryErr
}

func (s *OutboxStore) deliverSingleOutboxRow(
	ctx context.Context,
	row claimedOutboxRow,
	publishFn func(ctx context.Context, event domain.OutboxEvent) error,
) error {
	ev, err := s.openClaimedOutboxEvent(ctx, row)
	if err != nil {
		return err
	}
	if err := publishFn(ctx, ev); err != nil {
		return fmt.Errorf("publish outbox event %s (%s): %w", row.id, row.subject, err)
	}
	return nil
}

func markOutboxEventsPublished(ctx context.Context, tx pgx.Tx, ids []uuid.UUID) error {
	const markSQL = `
		UPDATE character_registry.outbox_events
		SET published_at = now()
		WHERE id = ANY($1) AND published_at IS NULL
	`
	if _, err := tx.Exec(ctx, markSQL, ids); err != nil {
		return fmt.Errorf("mark character_registry.outbox_events published: %w", mapPGError(err))
	}
	return nil
}

func claimPendingOutboxBatch(ctx context.Context, tx pgx.Tx, limit int) ([]claimedOutboxRow, error) {
	const claimSQL = `
		SELECT id, subject, payload_enc, headers, created_at
		FROM character_registry.outbox_events
		WHERE published_at IS NULL
		ORDER BY created_at ASC, id ASC
		LIMIT $1
		FOR UPDATE SKIP LOCKED
	`
	rows, err := tx.Query(ctx, claimSQL, limit)
	if err != nil {
		return nil, fmt.Errorf("claim pending outbox events: %w", mapPGError(err))
	}
	defer rows.Close()

	claimed := make([]claimedOutboxRow, 0, limit)
	for rows.Next() {
		var row claimedOutboxRow
		if scanErr := rows.Scan(&row.id, &row.subject, &row.payloadEnc, &row.headersRaw, &row.createdAt); scanErr != nil {
			return nil, fmt.Errorf("scan outbox event row: %w", scanErr)
		}
		claimed = append(claimed, row)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate outbox event rows: %w", err)
	}
	return claimed, nil
}

func (s *OutboxStore) openClaimedOutboxEvent(ctx context.Context, row claimedOutboxRow) (domain.OutboxEvent, error) {
	aad := crypto.ColumnAAD(schemaName, outboxTableName, outboxPayloadCol, row.id.String())
	payload, err := s.keyRing.Open(ctx, aad, row.payloadEnc)
	if err != nil {
		return domain.OutboxEvent{}, fmt.Errorf("decrypt outbox event %s payload_enc: %w", row.id, err)
	}

	var headers map[string]string
	if len(row.headersRaw) > 0 {
		if unmarshalErr := json.Unmarshal(row.headersRaw, &headers); unmarshalErr != nil {
			return domain.OutboxEvent{}, fmt.Errorf("decode outbox event %s headers: %w", row.id, unmarshalErr)
		}
	}
	if headers == nil {
		headers = map[string]string{}
	}

	return domain.OutboxEvent{
		ID:        row.id,
		Subject:   row.subject,
		Payload:   payload,
		Headers:   headers,
		CreatedAt: row.createdAt.UTC(),
	}, nil
}
