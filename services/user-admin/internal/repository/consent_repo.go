// SPDX-License-Identifier: BSD-3-Clause

package repository

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ladrost/princesspink/libs/uuid"
	"github.com/ladrost/princesspink/services/user-admin/internal/domain"
)

// ConsentRepository appends immutable GDPR Art. 7/8 proof-of-consent and
// age-threshold attestation rows into user_admin.user_consents (ADR-0025).
type ConsentRepository struct {
	pool DBTX
}

// NewConsentRepository constructs a [ConsentRepository] backed by pool.
func NewConsentRepository(pool *pgxpool.Pool) (*ConsentRepository, error) {
	if pool == nil {
		return nil, fmt.Errorf("%w: postgres pool is nil", domain.ErrInvalidArgument)
	}
	return newConsentRepository(pool)
}

func newConsentRepository(db DBTX) (*ConsentRepository, error) {
	if db == nil {
		return nil, fmt.Errorf("%w: postgres pool is nil", domain.ErrInvalidArgument)
	}
	return &ConsentRepository{pool: db}, nil
}

// AppendConsents inserts one or more immutable rows into user_admin.user_consents
// inside db.
func (r *ConsentRepository) AppendConsents(ctx context.Context, db DBTX, entries []domain.UserConsent) error {
	if db == nil {
		db = r.pool
	}
	if len(entries) == 0 {
		return nil
	}

	const insertSQL = `
		INSERT INTO user_admin.user_consents (
			id,
			user_id,
			purpose,
			granted,
			policy_version,
			policy_content_sha384,
			source,
			recorded_at
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
	`

	for i := range entries {
		entry := entries[i]
		if entry.ID.IsNil() {
			id, err := uuid.NewV7()
			if err != nil {
				return fmt.Errorf("generate consent UUIDv7: %w", err)
			}
			entry.ID = id
		}
		if entry.UserID.IsNil() {
			return fmt.Errorf("%w: consent user_id must not be nil", domain.ErrInvalidArgument)
		}
		if !entry.Purpose.IsValid() {
			return fmt.Errorf("%w: invalid consent purpose %q", domain.ErrInvalidArgument, entry.Purpose)
		}
		if !entry.Source.IsValid() {
			return fmt.Errorf("%w: invalid consent source %q", domain.ErrInvalidArgument, entry.Source)
		}
		recordedAt := entry.RecordedAt.UTC()
		if recordedAt.IsZero() {
			recordedAt = time.Now().UTC()
		}

		if _, err := db.Exec(
			ctx,
			insertSQL,
			entry.ID.String(),
			entry.UserID.String(),
			string(entry.Purpose),
			entry.Granted,
			entry.PolicyVersion,
			entry.PolicyContentSHA384,
			string(entry.Source),
			recordedAt,
		); err != nil {
			return fmt.Errorf("insert user_admin.user_consents[%d]: %w", i, err)
		}
	}
	return nil
}

// ListConsentsByUser returns all append-only consent rows recorded for userID
// ordered chronologically.
func (r *ConsentRepository) ListConsentsByUser(ctx context.Context, db DBTX, userID uuid.UserID) ([]domain.UserConsent, error) {
	return r.listConsentsByUser(ctx, db, userID, true)
}

// ListConsentsNewestFirst returns all append-only consent rows recorded for
// userID ordered newest first (recorded_at DESC, id DESC) for GDPR Art. 7
// effective-state resolution and audit history display (ADR-0025).
func (r *ConsentRepository) ListConsentsNewestFirst(ctx context.Context, db DBTX, userID uuid.UserID) ([]domain.UserConsent, error) {
	return r.listConsentsByUser(ctx, db, userID, false)
}

func (r *ConsentRepository) listConsentsByUser(ctx context.Context, db DBTX, userID uuid.UserID, ascending bool) ([]domain.UserConsent, error) {
	if db == nil {
		db = r.pool
	}
	if userID.IsNil() {
		return nil, fmt.Errorf("%w: user_id must not be nil", domain.ErrInvalidArgument)
	}

	query := `
		SELECT id, user_id, purpose, granted, policy_version, policy_content_sha384, source, recorded_at
		FROM user_admin.user_consents
		WHERE user_id = $1
		ORDER BY recorded_at DESC, id DESC
	`
	if ascending {
		query = `
			SELECT id, user_id, purpose, granted, policy_version, policy_content_sha384, source, recorded_at
			FROM user_admin.user_consents
			WHERE user_id = $1
			ORDER BY recorded_at ASC, id ASC
		`
	}
	rows, err := db.Query(ctx, query, userID.String())
	if err != nil {
		return nil, fmt.Errorf("select user_admin.user_consents: %w", err)
	}
	defer rows.Close()

	var result []domain.UserConsent
	for rows.Next() {
		var (
			rawID      string
			rawUserID  string
			rawPurpose string
			rawSource  string
			rec        domain.UserConsent
		)
		if scanErr := rows.Scan(
			&rawID,
			&rawUserID,
			&rawPurpose,
			&rec.Granted,
			&rec.PolicyVersion,
			&rec.PolicyContentSHA384,
			&rawSource,
			&rec.RecordedAt,
		); scanErr != nil {
			return nil, fmt.Errorf("scan user_admin.user_consents: %w", scanErr)
		}
		parsedID, err := uuid.ParseNonNil(rawID)
		if err != nil {
			return nil, fmt.Errorf("parse consent id: %w", err)
		}
		parsedUID, err := uuid.ParseUserID(rawUserID)
		if err != nil {
			return nil, fmt.Errorf("parse consent user_id: %w", err)
		}
		rec.ID = parsedID
		rec.UserID = parsedUID
		rec.Purpose = domain.ConsentPurpose(rawPurpose)
		rec.Source = domain.ConsentSource(rawSource)
		rec.RecordedAt = rec.RecordedAt.UTC()
		result = append(result, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate user_admin.user_consents: %w", err)
	}
	return result, nil
}
