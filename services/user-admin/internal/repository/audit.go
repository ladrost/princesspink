// SPDX-License-Identifier: BSD-3-Clause

package repository

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/ladrost/princesspink/libs/crypto"
	"github.com/ladrost/princesspink/libs/uuid"
	"github.com/ladrost/princesspink/services/user-admin/internal/domain"
)

const (
	auditTableName = "audit_logs"
)

// AuditRecorder sanitizes structural state maps against the ADR-0025 zero-PII
// policy, seals old_state_enc, new_state_enc, and metadata_enc with row-bound
// ppenc1 AEAD via libs/crypto, and writes append-only records into
// user_admin.audit_logs (ADR-0001, ADR-0010, ADR-0024, ADR-0025).
type AuditRecorder struct {
	keyRing        *crypto.KeyRing
	serviceVersion string
}

// NewAuditRecorder constructs an [AuditRecorder] backed by user-admin's schema
// [crypto.KeyRing] and embedded build SemVer.
func NewAuditRecorder(keyRing *crypto.KeyRing, serviceVersion string) (*AuditRecorder, error) {
	if keyRing == nil {
		return nil, fmt.Errorf("%w: key ring must not be nil", domain.ErrInvalidArgument)
	}
	ver := strings.TrimSpace(serviceVersion)
	if ver == "" {
		ver = "0.0.0-dev"
	}
	return &AuditRecorder{
		keyRing:        keyRing,
		serviceVersion: ver,
	}, nil
}

// Record sanitizes, seals, and appends a single zero-PII audit log entry inside
// db (typically the caller's active [pgx.Tx] so mutations and audits commit
// atomically).
func (r *AuditRecorder) Record(ctx context.Context, db DBTX, entry domain.AuditEntry) (uuid.UUID, error) {
	if r == nil || r.keyRing == nil {
		return uuid.Nil, fmt.Errorf("%w: audit recorder is not initialized", domain.ErrFailedPrecondition)
	}
	if db == nil {
		return uuid.Nil, fmt.Errorf("%w: database handle is nil", domain.ErrInvalidArgument)
	}
	if err := entry.Validate(); err != nil {
		return uuid.Nil, err
	}
	if err := SanitizeAuditEntry(entry); err != nil {
		return uuid.Nil, err
	}

	auditID := entry.ID
	if auditID.IsNil() {
		var err error
		auditID, err = uuid.NewV7()
		if err != nil {
			return uuid.Nil, fmt.Errorf("generate audit_logs uuidv7: %w", err)
		}
	}

	svcVersion := strings.TrimSpace(entry.ServiceVersion)
	if svcVersion == "" {
		svcVersion = r.serviceVersion
	}

	oldEnc, err := r.sealOptionalState(ctx, auditID, "old_state_enc", entry.OldState)
	if err != nil {
		return uuid.Nil, fmt.Errorf("seal audit old_state_enc: %w", err)
	}
	newEnc, err := r.sealOptionalState(ctx, auditID, "new_state_enc", entry.NewState)
	if err != nil {
		return uuid.Nil, fmt.Errorf("seal audit new_state_enc: %w", err)
	}

	metaMap := entry.Metadata
	if metaMap == nil {
		metaMap = map[string]any{}
	}
	metaEnc, err := r.sealRequiredState(ctx, auditID, "metadata_enc", metaMap)
	if err != nil {
		return uuid.Nil, fmt.Errorf("seal audit metadata_enc: %w", err)
	}

	var actorRole *string
	if entry.ActorRole != nil {
		roleStr := entry.ActorRole.String()
		actorRole = &roleStr
	}

	const insertAuditSQL = `
		INSERT INTO user_admin.audit_logs (
			id,
			actor_user_id,
			actor_role,
			action,
			target_type,
			target_id,
			group_id,
			correlation_id,
			service_version,
			old_state_enc,
			new_state_enc,
			metadata_enc
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)
	`

	if _, err := db.Exec(
		ctx,
		insertAuditSQL,
		auditID,
		entry.ActorUserID,
		actorRole,
		strings.TrimSpace(entry.Action),
		strings.TrimSpace(entry.TargetType),
		entry.TargetID,
		entry.GroupID,
		entry.CorrelationID,
		svcVersion,
		oldEnc,
		newEnc,
		metaEnc,
	); err != nil {
		return uuid.Nil, fmt.Errorf("insert user_admin.audit_logs: %w", MapPGError(err))
	}

	return auditID, nil
}

// OldNewSnapshot captures strongly typed pre-mutation (Old) and post-mutation
// (New) state returned atomically by a PostgreSQL 19 `RETURNING OLD.<col>,
// NEW.<col>` statement (ADR-0001, ADR-0010).
type OldNewSnapshot[T any] struct {
	// Old holds the pre-mutation row state returned via PostgreSQL 19 RETURNING OLD.
	Old T

	// New holds the post-mutation row state returned via PostgreSQL 19 RETURNING NEW.
	New T
}

// RecordReturningOldNew executes mutateFn (which runs a PostgreSQL 19
// `UPDATE ... RETURNING OLD.*, NEW.*` query inside tx), projects both captured
// snapshots into strictly non-PII maps via projectFn, sanitizes and seals them
// via [AuditRecorder.Record], and returns the created audit_logs UUIDv7 along
// with the captured snapshot.
func RecordReturningOldNew[T any](
	ctx context.Context,
	recorder *AuditRecorder,
	tx pgx.Tx,
	entry domain.AuditEntry,
	mutateFn func(ctx context.Context, tx pgx.Tx) (OldNewSnapshot[T], error),
	projectFn func(state T) map[string]any,
) (uuid.UUID, OldNewSnapshot[T], error) {
	var zero OldNewSnapshot[T]
	if recorder == nil {
		return uuid.Nil, zero, fmt.Errorf("%w: audit recorder is nil", domain.ErrInvalidArgument)
	}
	if tx == nil {
		return uuid.Nil, zero, fmt.Errorf("%w: transaction is nil", domain.ErrInvalidArgument)
	}
	if mutateFn == nil || projectFn == nil {
		return uuid.Nil, zero, fmt.Errorf("%w: mutation and projection callbacks are required", domain.ErrInvalidArgument)
	}

	snap, err := mutateFn(ctx, tx)
	if err != nil {
		return uuid.Nil, zero, err
	}

	entry.OldState = projectFn(snap.Old)
	entry.NewState = projectFn(snap.New)

	auditID, err := recorder.Record(ctx, tx, entry)
	if err != nil {
		return uuid.Nil, zero, err
	}
	return auditID, snap, nil
}

// DecryptedAuditStates holds the decrypted, verified JSON maps opened from a
// user_admin.audit_logs row using its row-bound AAD.
type DecryptedAuditStates struct {
	// OldState is the decrypted pre-mutation map (nil if old_state_enc was NULL).
	OldState map[string]any

	// NewState is the decrypted post-mutation map (nil if new_state_enc was NULL).
	NewState map[string]any

	// Metadata is the decrypted structured audit metadata map.
	Metadata map[string]any
}

// OpenStates decrypts and verifies old_state_enc, new_state_enc, and
// metadata_enc for auditID using canonical row-bound ColumnAAD.
func (r *AuditRecorder) OpenStates(
	ctx context.Context,
	auditID uuid.UUID,
	oldEnc, newEnc, metaEnc []byte,
) (DecryptedAuditStates, error) {
	if r == nil || r.keyRing == nil {
		return DecryptedAuditStates{}, fmt.Errorf("%w: audit recorder is not initialized", domain.ErrFailedPrecondition)
	}
	if auditID.IsNil() {
		return DecryptedAuditStates{}, fmt.Errorf("%w: audit id must not be nil", domain.ErrInvalidArgument)
	}

	oldState, err := r.openOptionalState(ctx, auditID, "old_state_enc", oldEnc)
	if err != nil {
		return DecryptedAuditStates{}, fmt.Errorf("open audit old_state_enc: %w", err)
	}
	newState, err := r.openOptionalState(ctx, auditID, "new_state_enc", newEnc)
	if err != nil {
		return DecryptedAuditStates{}, fmt.Errorf("open audit new_state_enc: %w", err)
	}
	meta, err := r.openOptionalState(ctx, auditID, "metadata_enc", metaEnc)
	if err != nil {
		return DecryptedAuditStates{}, fmt.Errorf("open audit metadata_enc: %w", err)
	}
	return DecryptedAuditStates{
		OldState: oldState,
		NewState: newState,
		Metadata: meta,
	}, nil
}

func (r *AuditRecorder) sealOptionalState(ctx context.Context, auditID uuid.UUID, column string, state map[string]any) ([]byte, error) {
	if state == nil {
		return nil, nil
	}
	return r.sealRequiredState(ctx, auditID, column, state)
}

func (r *AuditRecorder) sealRequiredState(ctx context.Context, auditID uuid.UUID, column string, state map[string]any) ([]byte, error) {
	sanitized, err := SanitizeAuditMap(state)
	if err != nil {
		return nil, err
	}
	encoded, err := json.Marshal(sanitized)
	if err != nil {
		return nil, fmt.Errorf("marshal sanitized audit state: %w", err)
	}
	aad := crypto.ColumnAAD(schemaName, auditTableName, column, auditID.String())
	ciphertext, err := r.keyRing.Seal(ctx, aad, encoded)
	if err != nil {
		return nil, fmt.Errorf("aead seal %s: %w", column, err)
	}
	return ciphertext, nil
}

func (r *AuditRecorder) openOptionalState(ctx context.Context, auditID uuid.UUID, column string, ciphertext []byte) (map[string]any, error) {
	if len(ciphertext) == 0 {
		return nil, nil
	}
	aad := crypto.ColumnAAD(schemaName, auditTableName, column, auditID.String())
	plain, err := r.keyRing.Open(ctx, aad, ciphertext)
	if err != nil {
		return nil, fmt.Errorf("aead open %s: %w", column, err)
	}
	var out map[string]any
	if err := json.Unmarshal(plain, &out); err != nil {
		return nil, fmt.Errorf("unmarshal audit %s json: %w", column, err)
	}
	return out, nil
}
