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

type preparedOutboxRow struct {
	id         uuid.UUID
	subject    string
	payloadEnc []byte
	headers    []byte
}

func (s *OutboxStore) enqueue(ctx context.Context, db DBTX, event domain.OutboxEvent) (uuid.UUID, error) {
	if err := s.validateEnqueueInput(db, event); err != nil {
		return uuid.Nil, err
	}
	row, err := s.prepareOutboxRow(ctx, event)
	if err != nil {
		return uuid.Nil, err
	}
	if err := insertChatOutboxRow(ctx, db, row); err != nil {
		return uuid.Nil, err
	}
	return row.id, nil
}

func (s *OutboxStore) validateEnqueueInput(db DBTX, event domain.OutboxEvent) error {
	switch {
	case s == nil || s.keyRing == nil:
		return fmt.Errorf("%w: outbox store is not initialized", domain.ErrFailedPrecondition)
	case db == nil:
		return fmt.Errorf("%w: database handle is nil", domain.ErrInvalidArgument)
	case strings.TrimSpace(event.Subject) == "":
		return fmt.Errorf("%w: outbox subject must not be empty", domain.ErrInvalidArgument)
	case len(event.Payload) == 0:
		return fmt.Errorf("%w: outbox payload must not be empty", domain.ErrInvalidArgument)
	default:
		return nil
	}
}

func (s *OutboxStore) prepareOutboxRow(ctx context.Context, event domain.OutboxEvent) (preparedOutboxRow, error) {
	rowID := event.ID
	if rowID.IsNil() {
		generatedID, err := uuid.NewV7()
		if err != nil {
			return preparedOutboxRow{}, fmt.Errorf("generate chat.outbox_events uuidv7: %w", err)
		}
		rowID = generatedID
	}

	headersJSON, err := encodeOutboxHeaders(event.Headers)
	if err != nil {
		return preparedOutboxRow{}, err
	}

	ciphertext, err := s.keyRing.Seal(ctx, s.payloadAAD(rowID), event.Payload)
	if err != nil {
		return preparedOutboxRow{}, fmt.Errorf("seal outbox payload_enc: %w", err)
	}

	return preparedOutboxRow{
		id:         rowID,
		subject:    strings.TrimSpace(event.Subject),
		payloadEnc: ciphertext,
		headers:    headersJSON,
	}, nil
}

func encodeOutboxHeaders(headers map[string]string) ([]byte, error) {
	if len(headers) == 0 {
		return []byte("{}"), nil
	}
	encoded, err := json.Marshal(headers)
	if err != nil {
		return nil, fmt.Errorf("marshal outbox headers: %w", err)
	}
	return encoded, nil
}

func insertChatOutboxRow(ctx context.Context, db DBTX, row preparedOutboxRow) error {
	const insertSQL = `
		INSERT INTO chat.outbox_events (id, producer_service, subject, payload_enc, headers)
		VALUES ($1, $2, $3, $4, $5)
	`
	if _, err := db.Exec(ctx, insertSQL, row.id, outboxProducerService, row.subject, row.payloadEnc, row.headers); err != nil {
		return fmt.Errorf("insert chat.outbox_events: %w", mapPGError(err))
	}
	return nil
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
	if err := s.ensureRelayReady(limit, publishFn); err != nil {
		return 0, err
	}

	var (
		delivered   int
		deliveryErr error
	)
	if txErr := withTx(ctx, s.pool, pgx.ReadCommitted, func(txCtx context.Context, tx pgx.Tx) error {
		delivered, deliveryErr = s.processPendingBatchTx(txCtx, tx, limit, publishFn)
		return nil
	}); txErr != nil {
		return 0, txErr
	}
	return delivered, deliveryErr
}

func (s *OutboxStore) ensureRelayReady(limit int, publishFn func(ctx context.Context, event domain.OutboxEvent) error) error {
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

func (s *OutboxStore) processPendingBatchTx(
	ctx context.Context,
	tx pgx.Tx,
	limit int,
	publishFn func(ctx context.Context, event domain.OutboxEvent) error,
) (int, error) {
	rows, err := fetchPendingOutboxRows(ctx, tx, limit)
	if err != nil {
		return 0, err
	}
	if len(rows) == 0 {
		return 0, nil
	}

	acknowledged, sendErr := s.publishRowsUntilError(ctx, rows, publishFn)
	if len(acknowledged) > 0 {
		if markErr := acknowledgeOutboxRows(ctx, tx, acknowledged); markErr != nil {
			return 0, markErr
		}
	}
	return len(acknowledged), sendErr
}

func (s *OutboxStore) publishRowsUntilError(
	ctx context.Context,
	rows []claimedOutboxRow,
	publishFn func(ctx context.Context, event domain.OutboxEvent) error,
) ([]uuid.UUID, error) {
	acknowledged := make([]uuid.UUID, 0, len(rows))
	for _, rec := range rows {
		if err := s.decryptAndPublishRow(ctx, rec, publishFn); err != nil {
			return acknowledged, err
		}
		acknowledged = append(acknowledged, rec.id)
	}
	return acknowledged, nil
}

func (s *OutboxStore) decryptAndPublishRow(
	ctx context.Context,
	rec claimedOutboxRow,
	publishFn func(ctx context.Context, event domain.OutboxEvent) error,
) error {
	ev, err := s.openOutboxRow(ctx, rec)
	if err != nil {
		return err
	}
	if pubErr := publishFn(ctx, ev); pubErr != nil {
		return fmt.Errorf("publish outbox event %s (%s): %w", rec.id, rec.subject, pubErr)
	}
	return nil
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

func (s *OutboxStore) openOutboxRow(ctx context.Context, rec claimedOutboxRow) (domain.OutboxEvent, error) {
	headers, err := parseOutboxHeaders(rec.id, rec.headersRaw)
	if err != nil {
		return domain.OutboxEvent{}, err
	}
	plaintext, err := s.keyRing.Open(ctx, s.payloadAAD(rec.id), rec.payloadEnc)
	if err != nil {
		return domain.OutboxEvent{}, fmt.Errorf("decrypt outbox event %s payload_enc: %w", rec.id, err)
	}
	return domain.OutboxEvent{
		ID:        rec.id,
		Subject:   rec.subject,
		Payload:   plaintext,
		Headers:   headers,
		CreatedAt: rec.createdAt,
	}, nil
}

func parseOutboxHeaders(eventID uuid.UUID, raw []byte) (map[string]string, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	var headers map[string]string
	if err := json.Unmarshal(raw, &headers); err != nil {
		return nil, fmt.Errorf("unmarshal outbox event %s headers: %w", eventID, err)
	}
	return headers, nil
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
