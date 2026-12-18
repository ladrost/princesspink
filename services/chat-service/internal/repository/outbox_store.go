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
	"github.com/ladrost/princesspink/services/chat-service/internal/domain"
)

const (
	outboxTableName       = "outbox_events"
	outboxPayloadCol      = "payload_enc"
	outboxProducerService = "chat-service"
)

// OutboxStore persists encrypted transactional outbox events inside caller
// transactions and claims/decrypts unpublished rows using PostgreSQL
// FOR UPDATE SKIP LOCKED scoped strictly to producer_service = 'chat-service'
// for safe multi-replica relay onto CHAT_WORLD, CHAT_GROUP, and CHAT_DM
// (ADR-0002, ADR-0024).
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

func (s *OutboxStore) payloadAAD(eventID uuid.UUID) crypto.AAD {
	return crypto.ColumnAAD(schemaName, outboxTableName, outboxPayloadCol, eventID.String())
}

func (s *OutboxStore) enqueue(ctx context.Context, db DBTX, event domain.OutboxEvent) (uuid.UUID, error) {
	if s == nil || s.keyRing == nil {
		return uuid.Nil, fmt.Errorf("%w: outbox store is not initialized", domain.ErrFailedPrecondition)
	}
	if db == nil {
		return uuid.Nil, fmt.Errorf("%w: database handle is nil", domain.ErrInvalidArgument)
	}
	if strings.TrimSpace(event.Subject) == "" {
		return uuid.Nil, fmt.Errorf("%w: outbox subject must not be empty", domain.ErrInvalidArgument)
	}
	if len(event.Payload) == 0 {
		return uuid.Nil, fmt.Errorf("%w: outbox payload must not be empty", domain.ErrInvalidArgument)
	}

	id := event.ID
	if id.IsNil() {
		genID, err := uuid.NewV7()
		if err != nil {
			return uuid.Nil, fmt.Errorf("generate chat.outbox_events uuidv7: %w", err)
		}
		id = genID
	}

	encodedHeaders := []byte("{}")
	if len(event.Headers) > 0 {
		var err error
		if encodedHeaders, err = json.Marshal(event.Headers); err != nil {
			return uuid.Nil, fmt.Errorf("marshal outbox headers: %w", err)
		}
	}

	sealed, err := s.keyRing.Seal(ctx, s.payloadAAD(id), event.Payload)
	if err != nil {
		return uuid.Nil, fmt.Errorf("seal outbox payload_enc: %w", err)
	}

	const sqlInsert = `
		INSERT INTO chat.outbox_events (id, producer_service, subject, payload_enc, headers)
		VALUES ($1, $2, $3, $4, $5)
	`
	if _, err := db.Exec(ctx, sqlInsert, id, outboxProducerService, strings.TrimSpace(event.Subject), sealed, encodedHeaders); err != nil {
		return uuid.Nil, fmt.Errorf("insert chat.outbox_events: %w", mapPGError(err))
	}
	return id, nil
}

type claimedOutboxRow struct {
	createdAt  time.Time
	subject    string
	headersRaw []byte
	payloadEnc []byte
	id         uuid.UUID
}

// RelayBatch claims up to limit unpublished rows from chat.outbox_events owned
// by chat-service using FOR UPDATE SKIP LOCKED, decrypts each payload_enc via
// row-bound ppenc1 AEAD, invokes publishFn, and marks acknowledged events with
// published_at = now().
func (s *OutboxStore) RelayBatch(
	ctx context.Context,
	limit int,
	publishFn func(ctx context.Context, event domain.OutboxEvent) error,
) (int, error) {
	if err := checkRelayBatchCall(s, limit, publishFn); err != nil {
		return 0, err
	}

	ackedCount := 0
	var deliveryErr error
	err := withTx(ctx, s.pool, pgx.ReadCommitted, func(txCtx context.Context, tx pgx.Tx) error {
		ackedCount, deliveryErr = s.relayPendingTx(txCtx, tx, limit, publishFn)
		return nil
	})
	if err != nil {
		return 0, err
	}
	return ackedCount, deliveryErr
}

func checkRelayBatchCall(s *OutboxStore, limit int, publishFn func(ctx context.Context, event domain.OutboxEvent) error) error {
	if s == nil || s.pool == nil || s.keyRing == nil {
		return fmt.Errorf("%w: outbox store is not initialized", domain.ErrFailedPrecondition)
	}
	if limit < 1 {
		return fmt.Errorf("%w: outbox batch limit must be >= 1 (got %d)", domain.ErrInvalidArgument, limit)
	}
	if publishFn == nil {
		return fmt.Errorf("%w: publish callback must not be nil", domain.ErrInvalidArgument)
	}
	return nil
}

func (s *OutboxStore) relayPendingTx(
	ctx context.Context,
	tx pgx.Tx,
	limit int,
	publishFn func(ctx context.Context, event domain.OutboxEvent) error,
) (int, error) {
	pending, claimErr := fetchPendingOutboxRows(ctx, tx, limit)
	if claimErr != nil || len(pending) == 0 {
		return 0, claimErr
	}

	var deliveryErr error
	ackedIDs := make([]uuid.UUID, 0, len(pending))
	for _, rec := range pending {
		ev, openErr := s.unsealRow(ctx, rec)
		if openErr != nil {
			deliveryErr = openErr
			break
		}
		if pubErr := publishFn(ctx, ev); pubErr != nil {
			deliveryErr = fmt.Errorf("publish outbox event %s (%s): %w", rec.id, rec.subject, pubErr)
			break
		}
		ackedIDs = append(ackedIDs, rec.id)
	}

	if len(ackedIDs) == 0 {
		return 0, deliveryErr
	}
	if markErr := acknowledgeOutboxRows(ctx, tx, ackedIDs); markErr != nil {
		return 0, markErr
	}
	return len(ackedIDs), deliveryErr
}

func fetchPendingOutboxRows(ctx context.Context, tx pgx.Tx, limit int) ([]claimedOutboxRow, error) {
	const sqlClaim = `
		SELECT id, subject, payload_enc, headers, created_at
		FROM chat.outbox_events
		WHERE published_at IS NULL
			AND producer_service = $1
		ORDER BY created_at ASC, id ASC
		LIMIT $2
		FOR UPDATE SKIP LOCKED
	`
	rows, err := tx.Query(ctx, sqlClaim, outboxProducerService, limit)
	if err != nil {
		return nil, fmt.Errorf("claim pending outbox events: %w", mapPGError(err))
	}
	claimed, collectErr := pgx.CollectRows(rows, scanOutboxRow)
	if collectErr != nil {
		return nil, fmt.Errorf("collect outbox event rows: %w", collectErr)
	}
	return claimed, nil
}

func scanOutboxRow(r pgx.CollectableRow) (claimedOutboxRow, error) {
	var rec claimedOutboxRow
	if err := r.Scan(&rec.id, &rec.subject, &rec.payloadEnc, &rec.headersRaw, &rec.createdAt); err != nil {
		return claimedOutboxRow{}, fmt.Errorf("scan outbox event row: %w", err)
	}
	return rec, nil
}

func (s *OutboxStore) unsealRow(ctx context.Context, rec claimedOutboxRow) (domain.OutboxEvent, error) {
	plaintext, err := s.keyRing.Open(ctx, s.payloadAAD(rec.id), rec.payloadEnc)
	if err != nil {
		return domain.OutboxEvent{}, fmt.Errorf("decrypt outbox event %s payload_enc: %w", rec.id, err)
	}

	var headers map[string]string
	if len(rec.headersRaw) > 0 {
		if jsonErr := json.Unmarshal(rec.headersRaw, &headers); jsonErr != nil {
			return domain.OutboxEvent{}, fmt.Errorf("unmarshal outbox event %s headers: %w", rec.id, jsonErr)
		}
	}

	return domain.OutboxEvent{
		CreatedAt: rec.createdAt,
		Headers:   headers,
		ID:        rec.id,
		Payload:   plaintext,
		Subject:   rec.subject,
	}, nil
}

func acknowledgeOutboxRows(ctx context.Context, tx pgx.Tx, ids []uuid.UUID) error {
	const sqlAck = `
		UPDATE chat.outbox_events
		SET published_at = now()
		WHERE id = ANY($1)
			AND producer_service = $2
	`
	if _, err := tx.Exec(ctx, sqlAck, ids, outboxProducerService); err != nil {
		return fmt.Errorf("mark outbox events published: %w", mapPGError(err))
	}
	return nil
}
