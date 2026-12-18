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
	"github.com/ladrost/princesspink/services/chat-world-registry/internal/domain"
)

const (
	outboxTableName       = "outbox_events"
	outboxPayloadCol      = "payload_enc"
	outboxProducerService = "chat-world-registry"
)

// OutboxStore persists encrypted transactional outbox events inside caller
// transactions and claims/decrypts unpublished rows using PostgreSQL
// FOR UPDATE SKIP LOCKED scoped strictly to producer_service =
// 'chat-world-registry' for safe multi-replica relay onto NATS JetStream
// stream CHAT_WORLD (ADR-0002, ADR-0005, ADR-0024).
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
	if db == nil {
		return uuid.Nil, fmt.Errorf("%w: database handle is nil", domain.ErrInvalidArgument)
	}
	if err := event.Validate(); err != nil {
		return uuid.Nil, err
	}

	eventID, payloadEnc, headersJSON, err := s.prepareEncryptedOutboxRow(ctx, event)
	if err != nil {
		return uuid.Nil, err
	}

	const insertOutboxSQL = `
		INSERT INTO chat.outbox_events (id, producer_service, subject, payload_enc, headers)
		VALUES ($1, $2, $3, $4, $5)
	`
	if _, err := db.Exec(ctx, insertOutboxSQL, eventID, outboxProducerService, strings.TrimSpace(event.Subject), payloadEnc, headersJSON); err != nil {
		return uuid.Nil, fmt.Errorf("insert chat.outbox_events: %w", mapPGError(err))
	}
	return eventID, nil
}

func (s *OutboxStore) prepareEncryptedOutboxRow(ctx context.Context, event domain.OutboxEvent) (uuid.UUID, []byte, []byte, error) {
	eventID := event.ID
	if eventID.IsNil() {
		generated, err := uuid.NewV7()
		if err != nil {
			return uuid.Nil, nil, nil, fmt.Errorf("generate chat.outbox_events uuidv7: %w", err)
		}
		eventID = generated
	}

	aad := crypto.ColumnAAD(schemaName, outboxTableName, outboxPayloadCol, eventID.String())
	payloadEnc, err := s.keyRing.Seal(ctx, aad, event.Payload)
	if err != nil {
		return uuid.Nil, nil, nil, fmt.Errorf("seal outbox payload_enc: %w", err)
	}

	headersJSON := []byte("{}")
	if len(event.Headers) > 0 {
		headersJSON, err = json.Marshal(event.Headers)
		if err != nil {
			return uuid.Nil, nil, nil, fmt.Errorf("marshal outbox headers: %w", err)
		}
	}
	return eventID, payloadEnc, headersJSON, nil
}

type claimedOutboxRow struct {
	headersRaw []byte
	payloadEnc []byte
	subject    string
	createdAt  time.Time
	id         uuid.UUID
}

// RelayBatch claims up to limit unpublished rows from chat.outbox_events
// owned by chat-world-registry using FOR UPDATE SKIP LOCKED inside a short
// transaction, decrypts each payload_enc via row-bound ppenc1 AEAD, invokes
// publishFn for each event, and marks every successfully published event with
// published_at = now().
func (s *OutboxStore) RelayBatch(
	ctx context.Context,
	limit int,
	publishFn func(ctx context.Context, event domain.OutboxEvent) error,
) (int, error) {
	if err := s.validateRelayArgs(limit, publishFn); err != nil {
		return 0, err
	}

	var (
		publishedCount int
		publishErr     error
	)

	txErr := withTx(ctx, s.pool, pgx.ReadCommitted, func(txCtx context.Context, tx pgx.Tx) error {
		claimed, err := claimPendingOutboxBatch(txCtx, tx, limit)
		if err != nil || len(claimed) == 0 {
			return err
		}

		publishedIDs, dispatchErr := s.dispatchClaimedOutboxBatch(txCtx, claimed, publishFn)
		publishErr = dispatchErr
		if markErr := markOutboxBatchPublished(txCtx, tx, publishedIDs); markErr != nil {
			return markErr
		}
		publishedCount = len(publishedIDs)
		return nil
	})
	if txErr != nil {
		return 0, txErr
	}
	return publishedCount, publishErr
}

func (s *OutboxStore) validateRelayArgs(limit int, publishFn func(ctx context.Context, event domain.OutboxEvent) error) error {
	switch {
	case s == nil || s.pool == nil || s.keyRing == nil:
		return fmt.Errorf("%w: outbox store is not initialized", domain.ErrFailedPrecondition)
	case limit < 1:
		return fmt.Errorf("%w: outbox batch limit must be >= 1 (got %d)", domain.ErrInvalidArgument, limit)
	case publishFn == nil:
		return fmt.Errorf("%w: publish callback must not be nil", domain.ErrInvalidArgument)
	default:
		return nil
	}
}

func claimPendingOutboxBatch(ctx context.Context, tx pgx.Tx, limit int) ([]claimedOutboxRow, error) {
	const claimSQL = `
		SELECT id, subject, payload_enc, headers, created_at
		FROM chat.outbox_events
		WHERE published_at IS NULL
			AND producer_service = $1
		ORDER BY created_at ASC, id ASC
		LIMIT $2
		FOR UPDATE SKIP LOCKED
	`
	rows, err := tx.Query(ctx, claimSQL, outboxProducerService, limit)
	if err != nil {
		return nil, fmt.Errorf("claim pending outbox events: %w", mapPGError(err))
	}
	defer rows.Close()

	claimed, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (claimedOutboxRow, error) {
		var row claimedOutboxRow
		if scanErr := r.Scan(&row.id, &row.subject, &row.payloadEnc, &row.headersRaw, &row.createdAt); scanErr != nil {
			return claimedOutboxRow{}, fmt.Errorf("scan outbox event row: %w", scanErr)
		}
		return row, nil
	})
	if err != nil {
		return nil, fmt.Errorf("collect outbox event rows: %w", err)
	}
	return claimed, nil
}

func (s *OutboxStore) dispatchClaimedOutboxBatch(
	ctx context.Context,
	claimed []claimedOutboxRow,
	publishFn func(ctx context.Context, event domain.OutboxEvent) error,
) ([]uuid.UUID, error) {
	publishedIDs := make([]uuid.UUID, 0, len(claimed))
	for _, row := range claimed {
		event, err := s.openClaimedOutboxEvent(ctx, row)
		if err != nil {
			return publishedIDs, err
		}
		if err := publishFn(ctx, event); err != nil {
			return publishedIDs, fmt.Errorf("publish outbox event %s (%s): %w", row.id, row.subject, err)
		}
		publishedIDs = append(publishedIDs, row.id)
	}
	return publishedIDs, nil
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
			return domain.OutboxEvent{}, fmt.Errorf("unmarshal outbox event %s headers: %w", row.id, unmarshalErr)
		}
	}

	return domain.OutboxEvent{
		ID:        row.id,
		Subject:   row.subject,
		Payload:   payload,
		Headers:   headers,
		CreatedAt: row.createdAt,
	}, nil
}

func markOutboxBatchPublished(ctx context.Context, tx pgx.Tx, ids []uuid.UUID) error {
	if len(ids) == 0 {
		return nil
	}
	const markPublishedSQL = `
		UPDATE chat.outbox_events
		SET published_at = now()
		WHERE id = ANY($1)
			AND producer_service = $2
	`
	if _, err := tx.Exec(ctx, markPublishedSQL, ids, outboxProducerService); err != nil {
		return fmt.Errorf("mark outbox events published: %w", mapPGError(err))
	}
	return nil
}
