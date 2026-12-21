// SPDX-License-Identifier: BSD-3-Clause

package repository

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/ladrost/princesspink/libs/crypto"
	"github.com/ladrost/princesspink/libs/uuid"
	"github.com/ladrost/princesspink/services/character-registry/internal/domain"
)

const (
	transferTableName       = "character_transfers"
	transferNoteCol         = "note_enc"
	transferRevertReasonCol = "reversion_reason_enc"
	transferSeatSnapshotCol = "prior_group_seat_snapshot_enc"
	transferExpiryWallDur   = domain.DefaultTransferExpiryDuration
)

// TransferGroupContext describes a character's active Group binding resolved
// authoritatively from character_registry.group_character_participations and
// user-admin Group metadata.
type TransferGroupContext struct {
	Scope domain.TransferScope
	// GroupID is set iff Scope == TransferScopeInGroup.
	GroupID *uuid.UUID
	// GroupArchived is true when an underlying group already transitioned to ARCHIVED.
	GroupArchived bool
}

// InitiateTransferParams configures transactional creation of a PENDING GIFT or
// REQUEST character transfer.
type InitiateTransferParams struct {
	Actor                     domain.Actor
	CharacterID               uuid.UUID
	TransferType              domain.TransferType
	CounterpartyUserID        uuid.UUID
	Note                      string
	Now                       time.Time
	MaxPendingRequestsPerUser int
	PostDeclineCooldown       time.Duration
	ServiceVersion            string
	ResolveGroupContext       func(ctx context.Context, identity domain.CharacterIdentity, activeParticipations []domain.GroupParticipation) (TransferGroupContext, error)
	InitiatedEventBuilder     func(t domain.CharacterTransfer) (*domain.OutboxEvent, error)
	ExpiredEventBuilder       func(t domain.CharacterTransfer) (*domain.OutboxEvent, error)
}

// AcceptTransferParams configures transactional dual-acceptance completion (or
// atomic lazy expiration/stale-context closure) of a PENDING character transfer.
type AcceptTransferParams struct {
	Actor                 domain.Actor
	TransferID            uuid.UUID
	ExpectedScope         *domain.TransferScope
	Now                   time.Time
	ServiceVersion        string
	VerifyAcceptContext   func(ctx context.Context, t domain.CharacterTransfer, identity domain.CharacterIdentity, activeParticipations []domain.GroupParticipation) (domain.TransferCancellationReason, error)
	SyncGroupSeat         func(ctx context.Context, t domain.CharacterTransfer) ([]byte, error)
	CompletedEventBuilder func(t domain.CharacterTransfer) (*domain.OutboxEvent, error)
	CancelledEventBuilder func(t domain.CharacterTransfer) (*domain.OutboxEvent, error)
}

// AcceptTransferResult reports either a COMPLETED transfer or a durably
// committed lazy EXPIRED / CANCELED closure requiring ErrFailedPrecondition.
type AcceptTransferResult struct {
	Transfer           domain.CharacterTransfer
	LazyExpired        bool
	CancellationReason domain.TransferCancellationReason
}

// ProlongTransferParams configures initiator-only +7d prolongation (0 -> 3).
type ProlongTransferParams struct {
	Actor                 domain.Actor
	TransferID            uuid.UUID
	Now                   time.Time
	ServiceVersion        string
	ProlongedEventBuilder func(t domain.CharacterTransfer) (*domain.OutboxEvent, error)
	ExpiredEventBuilder   func(t domain.CharacterTransfer) (*domain.OutboxEvent, error)
}

// ProlongTransferResult packages either the prolonged PENDING transfer or a
// durably committed lazy EXPIRED closure.
type ProlongTransferResult struct {
	Transfer    domain.CharacterTransfer
	LazyExpired bool
}

// ClosePendingTransferParams configures counterparty decline or initiator
// withdrawal of an open PENDING transfer (with atomic lazy expiration).
type ClosePendingTransferParams struct {
	Actor                 domain.Actor
	TransferID            uuid.UUID
	Now                   time.Time
	ServiceVersion        string
	CancelledEventBuilder func(t domain.CharacterTransfer) (*domain.OutboxEvent, error)
}

// ClosePendingTransferResult packages the closed transfer or lazy expiration.
type ClosePendingTransferResult struct {
	Transfer    domain.CharacterTransfer
	LazyExpired bool
}

// RevertGroupTransferParams configures managing-GM reversal of the latest
// reversible IN_GROUP COMPLETED transfer prior to Group archival.
type RevertGroupTransferParams struct {
	Actor                domain.Actor
	GroupID              uuid.UUID
	TransferID           uuid.UUID
	ReversionReason      string
	Now                  time.Time
	ServiceVersion       string
	VerifyRevertAllowed  func(ctx context.Context, t domain.CharacterTransfer) error
	RestoreGroupSeat     func(ctx context.Context, t domain.CharacterTransfer) error
	RevertedEventBuilder func(t domain.CharacterTransfer) (*domain.OutboxEvent, error)
}

// ListTransfersParams configures paginated transfer queries with automatic
// scope-local lazy expiration finalization.
type ListTransfersParams struct {
	Actor                 domain.Actor
	FilterScope           domain.TransferFilterScope
	GroupID               *uuid.UUID
	StatusFilter          *domain.TransferStatus
	Cursor                string
	PageSize              int
	Now                   time.Time
	ServiceVersion        string
	CancelledEventBuilder func(t domain.CharacterTransfer) (*domain.OutboxEvent, error)
}

// ListTransfersResult packages paginated transfers and whether lazy expiration
// wrote any outbox events.
type ListTransfersResult struct {
	Transfers    []domain.CharacterTransfer
	NextCursor   string
	HasMore      bool
	ExpiredCount int
}

// SealGroupTransfersParams configures synchronous or event-reconciled sealing
// of COMPLETED IN_GROUP transfers and cancellation of PENDING IN_GROUP offers.
type SealGroupTransfersParams struct {
	GroupID               uuid.UUID
	ArchivedAt            time.Time
	ServiceVersion        string
	CancelledEventBuilder func(t domain.CharacterTransfer) (*domain.OutboxEvent, error)
	SealedEventBuilder    func(groupID uuid.UUID, sealedCount, cancelledCount int32, sealedAt time.Time) (*domain.OutboxEvent, error)
}

type rawTransferRow struct {
	expiresAt          time.Time
	createdAt          time.Time
	id                 uuid.UUID
	characterID        uuid.UUID
	fromUserID         uuid.UUID
	toUserID           uuid.UUID
	initiatorUserID    uuid.UUID
	transferType       string
	transferScope      string
	status             string
	serviceVersion     string
	characterNameEnc   []byte
	reversionReasonEnc []byte
	noteEnc            []byte
	groupID            *uuid.UUID
	cancellationReason *string
	fromAcceptedAt     *time.Time
	toAcceptedAt       *time.Time
	lastProlongedAt    *time.Time
	completedAt        *time.Time
	irreversibleAt     *time.Time
	revertedByGMID     *uuid.UUID
	revertedAt         *time.Time
	prolongationCount  int32
	isReversible       bool
}

// InitiateTransfer creates an asynchronous PENDING GIFT or REQUEST offer with
// 7-day UTC wall-clock expiration and atomic single-PENDING conflict safety.
func (r *RegistryRepo) InitiateTransfer(
	ctx context.Context,
	p InitiateTransferParams,
) (domain.CharacterTransfer, bool, error) {
	if err := r.ensureReady(); err != nil {
		return domain.CharacterTransfer{}, false, err
	}

	var (
		created        domain.CharacterTransfer
		lazyExpiredAny bool
	)
	utcNow := p.Now.UTC().Truncate(time.Microsecond)

	err := withTx(ctx, r.pool, pgx.ReadCommitted, func(txCtx context.Context, tx pgx.Tx) error {
		identity, err := r.loadCharacterIdentityTx(txCtx, tx, p.CharacterID, true)
		if err != nil {
			return err
		}
		if identity.OwnerUserID == nil {
			return fmt.Errorf("%w: unowned NPC characters cannot use player-to-player transfers (use NPC_OWNERSHIP_CLAIM)", domain.ErrFailedPrecondition)
		}
		if identity.DateOfBirth == nil || (identity.LifecycleState != domain.LifecycleAlive && identity.LifecycleState != domain.LifecycleDeceased) {
			return fmt.Errorf("%w: unborn or prenatal-loss characters cannot be transferred", domain.ErrFailedPrecondition)
		}

		var (
			fromUserID, toUserID, initiatorUserID uuid.UUID
			fromAcceptedAt, toAcceptedAt          *time.Time
		)
		switch p.TransferType {
		case domain.TransferTypeGift:
			if *identity.OwnerUserID != p.Actor.UserID {
				return fmt.Errorf("%w: only the owning Player may initiate a GIFT transfer", domain.ErrPermissionDenied)
			}
			fromUserID = p.Actor.UserID
			toUserID = p.CounterpartyUserID
			initiatorUserID = p.Actor.UserID
			fromAcceptedAt = &utcNow
		case domain.TransferTypeRequest:
			if *identity.OwnerUserID != p.CounterpartyUserID {
				return fmt.Errorf("%w: counterparty_user_id must match the character's current owner", domain.ErrFailedPrecondition)
			}
			fromUserID = p.CounterpartyUserID
			toUserID = p.Actor.UserID
			initiatorUserID = p.Actor.UserID
			toAcceptedAt = &utcNow
		default:
			return fmt.Errorf("%w: unsupported transfer_type %q", domain.ErrInvalidArgument, p.TransferType)
		}

		// Lazily finalize any overdue PENDING transfer for this character first so
		// its partial unique slot releases immediately after 7d UTC expiration.
		expCount, expErr := r.expireOverduePendingTx(txCtx, tx, utcNow, p.ServiceVersion, `AND t.character_id = $3`, []any{p.CharacterID}, p.ExpiredEventBuilder)
		if expErr != nil {
			return expErr
		}
		lazyExpiredAny = expCount > 0

		var existingPending bool
		if chkErr := tx.QueryRow(txCtx, `
			SELECT EXISTS (
				SELECT 1 FROM character_registry.character_transfers
				WHERE character_id = $1 AND status = 'PENDING'
			)
		`, p.CharacterID).Scan(&existingPending); chkErr != nil {
			return fmt.Errorf("check existing pending transfer: %w", mapPGError(chkErr))
		}
		if existingPending {
			return fmt.Errorf("%w: character %s already has an open PENDING transfer", domain.ErrConflict, p.CharacterID)
		}

		if p.TransferType == domain.TransferTypeRequest {
			if p.MaxPendingRequestsPerUser > 0 {
				var activeReqCount int
				if cntErr := tx.QueryRow(txCtx, `
					SELECT COUNT(*)::int
					FROM character_registry.character_transfers
					WHERE initiator_user_id = $1
					  AND transfer_type = 'REQUEST'
					  AND status = 'PENDING'
				`, initiatorUserID).Scan(&activeReqCount); cntErr != nil {
					return fmt.Errorf("count pending transfer requests: %w", mapPGError(cntErr))
				}
				if activeReqCount >= p.MaxPendingRequestsPerUser {
					return fmt.Errorf("%w: active pending REQUEST quota (%d) reached", domain.ErrFailedPrecondition, p.MaxPendingRequestsPerUser)
				}
			}
			if p.PostDeclineCooldown > 0 {
				cutoff := utcNow.Add(-p.PostDeclineCooldown)
				var recentlyDeclined bool
				if cdErr := tx.QueryRow(txCtx, `
					SELECT EXISTS (
						SELECT 1
						FROM character_registry.character_transfers
						WHERE character_id = $1
						  AND to_user_id = $2
						  AND transfer_type = 'REQUEST'
						  AND status = 'DECLINED'
						  AND created_at >= $3
					)
				`, p.CharacterID, toUserID, cutoff).Scan(&recentlyDeclined); cdErr != nil {
					return fmt.Errorf("check post-decline transfer request cooldown: %w", mapPGError(cdErr))
				}
				if recentlyDeclined {
					return fmt.Errorf("%w: post-decline cooldown active before re-requesting character %s", domain.ErrFailedPrecondition, p.CharacterID)
				}
			}
		}

		activeParts, err := loadActiveParticipationsTx(txCtx, tx, p.CharacterID)
		if err != nil {
			return err
		}
		if p.ResolveGroupContext == nil {
			return fmt.Errorf("%w: group context resolver callback is required", domain.ErrFailedPrecondition)
		}
		gCtx, err := p.ResolveGroupContext(txCtx, identity, activeParts)
		if err != nil {
			return err
		}
		if !gCtx.Scope.Valid() {
			return fmt.Errorf("%w: invalid resolved transfer scope %q", domain.ErrFailedPrecondition, gCtx.Scope)
		}
		if gCtx.Scope == domain.TransferScopeInGroup && (gCtx.GroupID == nil || gCtx.GroupID.IsNil()) {
			return fmt.Errorf("%w: IN_GROUP transfer requires non-nil group_id", domain.ErrFailedPrecondition)
		}
		if gCtx.Scope == domain.TransferScopeOutsideGroup {
			gCtx.GroupID = nil
		}

		transferID, err := uuid.NewV7()
		if err != nil {
			return fmt.Errorf("generate transfer_id uuidv7: %w", err)
		}

		var noteEnc []byte
		if p.Note != "" {
			aad := crypto.ColumnAAD(schemaName, transferTableName, transferNoteCol, transferID.String())
			noteEnc, err = r.keyRing.Seal(txCtx, aad, []byte(p.Note))
			if err != nil {
				return fmt.Errorf("seal transfer note_enc: %w", err)
			}
		}

		expiresAt := utcNow.Add(transferExpiryWallDur)
		const insertSQL = `
			INSERT INTO character_registry.character_transfers (
				id, character_id, transfer_type, transfer_scope, group_id,
				from_user_id, to_user_id, initiator_user_id, status,
				from_user_accepted_at, to_user_accepted_at,
				prolongation_count, expires_at, is_reversible,
				note_enc, service_version, created_at
			)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, 'PENDING', $9, $10, 0, $11, false, $12, $13, $14)
		`
		if _, err := tx.Exec(txCtx, insertSQL,
			transferID, p.CharacterID, string(p.TransferType), string(gCtx.Scope), gCtx.GroupID,
			fromUserID, toUserID, initiatorUserID,
			fromAcceptedAt, toAcceptedAt,
			expiresAt, noteEnc, p.ServiceVersion, utcNow,
		); err != nil {
			return fmt.Errorf("insert character_transfer: %w", mapPGError(err))
		}

		created = domain.CharacterTransfer{
			ID:                 transferID,
			CharacterID:        p.CharacterID,
			CharacterName:      identity.Name,
			TransferType:       p.TransferType,
			TransferScope:      gCtx.Scope,
			GroupID:            gCtx.GroupID,
			FromUserID:         fromUserID,
			ToUserID:           toUserID,
			InitiatorUserID:    initiatorUserID,
			Status:             domain.TransferStatusPending,
			FromUserAcceptedAt: fromAcceptedAt,
			ToUserAcceptedAt:   toAcceptedAt,
			ProlongationCount:  0,
			ExpiresAt:          expiresAt,
			IsReversible:       false,
			Note:               p.Note,
			ServiceVersion:     p.ServiceVersion,
			CreatedAt:          utcNow,
		}

		if err := r.enqueueTransferEventTx(txCtx, tx, created, p.InitiatedEventBuilder); err != nil {
			return err
		}
		return nil
	})
	return created, lazyExpiredAny, err
}

// AcceptTransfer atomically verifies counterparty consent, expiry, account
// status, and unchanged Group scope under FOR UPDATE locking, executes
// `UPDATE characters SET owner_user_id = ... RETURNING OLD, NEW`, and commits
// either COMPLETED or lazy EXPIRED/CANCELED transitions cleanly.
func (r *RegistryRepo) AcceptTransfer(
	ctx context.Context,
	p AcceptTransferParams,
) (AcceptTransferResult, error) {
	if err := r.ensureReady(); err != nil {
		return AcceptTransferResult{}, err
	}

	var out AcceptTransferResult
	utcNow := p.Now.UTC().Truncate(time.Microsecond)

	err := withTx(ctx, r.pool, pgx.ReadCommitted, func(txCtx context.Context, tx pgx.Tx) error {
		tr, err := r.loadTransferForUpdateTx(txCtx, tx, p.TransferID)
		if err != nil {
			return err
		}

		expectedCounterparty := tr.ToUserID
		if tr.TransferType == domain.TransferTypeRequest {
			expectedCounterparty = tr.FromUserID
		}
		if p.Actor.UserID != expectedCounterparty {
			return fmt.Errorf("%w: only the transfer counterparty may accept transfer %s", domain.ErrPermissionDenied, tr.ID)
		}
		if tr.Status != domain.TransferStatusPending {
			return fmt.Errorf("%w: transfer %s is already in status %s", domain.ErrFailedPrecondition, tr.ID, tr.Status)
		}

		if !tr.ExpiresAt.After(utcNow) {
			expired, expErr := r.commitLazyExpiredTransferTx(txCtx, tx, tr, p.ServiceVersion, p.CancelledEventBuilder)
			if expErr != nil {
				return expErr
			}
			out = AcceptTransferResult{Transfer: expired, LazyExpired: true}
			return nil
		}

		if p.ExpectedScope != nil && p.ExpectedScope.Valid() && *p.ExpectedScope != tr.TransferScope {
			return fmt.Errorf("%w: expected_transfer_scope %s does not match transfer scope %s", domain.ErrFailedPrecondition, *p.ExpectedScope, tr.TransferScope)
		}

		identity, err := r.loadCharacterIdentityTx(txCtx, tx, tr.CharacterID, true)
		if err != nil {
			return err
		}
		if identity.OwnerUserID == nil || *identity.OwnerUserID != tr.FromUserID {
			canceledTr, cErr := r.commitLazyCancelledTransferTx(txCtx, tx, tr, domain.TransferCancelContextChanged, utcNow, p.ServiceVersion, p.CancelledEventBuilder)
			if cErr != nil {
				return cErr
			}
			out = AcceptTransferResult{Transfer: canceledTr, CancellationReason: domain.TransferCancelContextChanged}
			return nil
		}

		activeParts, err := loadActiveParticipationsTx(txCtx, tx, tr.CharacterID)
		if err != nil {
			return err
		}
		if p.VerifyAcceptContext != nil {
			cancelReason, verErr := p.VerifyAcceptContext(txCtx, tr, identity, activeParts)
			if verErr != nil {
				return verErr
			}
			if cancelReason != "" {
				canceledTr, cErr := r.commitLazyCancelledTransferTx(txCtx, tx, tr, cancelReason, utcNow, p.ServiceVersion, p.CancelledEventBuilder)
				if cErr != nil {
					return cErr
				}
				out = AcceptTransferResult{Transfer: canceledTr, CancellationReason: cancelReason}
				return nil
			}
		}

		var seatSnapEnc []byte
		if tr.TransferScope == domain.TransferScopeInGroup && p.SyncGroupSeat != nil {
			snapPlain, seatErr := p.SyncGroupSeat(txCtx, tr)
			if seatErr != nil {
				return seatErr
			}
			if len(snapPlain) > 0 {
				aad := crypto.ColumnAAD(schemaName, transferTableName, transferSeatSnapshotCol, tr.ID.String())
				seatSnapEnc, err = r.keyRing.Seal(txCtx, aad, snapPlain)
				if err != nil {
					return fmt.Errorf("seal prior_group_seat_snapshot_enc: %w", err)
				}
			}
		}

		var oldOwner, newOwner *uuid.UUID
		if updCharErr := tx.QueryRow(txCtx, `
			UPDATE character_registry.characters
			SET owner_user_id = $2, updated_at = now()
			WHERE id = $1 AND owner_user_id = $3
			RETURNING OLD.owner_user_id, NEW.owner_user_id
		`, tr.CharacterID, tr.ToUserID, tr.FromUserID).Scan(&oldOwner, &newOwner); updCharErr != nil {
			if errors.Is(updCharErr, pgx.ErrNoRows) {
				return fmt.Errorf("%w: character ownership changed concurrently", domain.ErrConflict)
			}
			return fmt.Errorf("transfer character owner_user_id: %w", mapPGError(updCharErr))
		}

		fromAccepted := tr.FromUserAcceptedAt
		toAccepted := tr.ToUserAcceptedAt
		if tr.TransferType == domain.TransferTypeGift {
			toAccepted = &utcNow
		} else {
			fromAccepted = &utcNow
		}

		isReversible := tr.TransferScope == domain.TransferScopeInGroup
		var irreversibleAt *time.Time
		if !isReversible {
			irreversibleAt = &utcNow
		}

		if _, updTrErr := tx.Exec(txCtx, `
			UPDATE character_registry.character_transfers
			SET status = 'COMPLETED',
			    from_user_accepted_at = $2,
			    to_user_accepted_at = $3,
			    completed_at = $4,
			    is_reversible = $5,
			    irreversible_at = $6,
			    prior_group_seat_snapshot_enc = COALESCE($7, prior_group_seat_snapshot_enc),
			    service_version = $8
			WHERE id = $1
		`, tr.ID, fromAccepted, toAccepted, utcNow, isReversible, irreversibleAt, seatSnapEnc, p.ServiceVersion); updTrErr != nil {
			return fmt.Errorf("complete character_transfer: %w", mapPGError(updTrErr))
		}

		tr.Status = domain.TransferStatusCompleted
		tr.FromUserAcceptedAt = fromAccepted
		tr.ToUserAcceptedAt = toAccepted
		tr.CompletedAt = &utcNow
		tr.IsReversible = isReversible
		tr.IrreversibleAt = irreversibleAt
		tr.ServiceVersion = p.ServiceVersion

		if err := r.enqueueTransferEventTx(txCtx, tx, tr, p.CompletedEventBuilder); err != nil {
			return err
		}

		out = AcceptTransferResult{Transfer: tr}
		return nil
	})
	return out, err
}

// ProlongTransfer allows strictly initiator_user_id to extend an open PENDING
// offer by +7 UTC days up to 3 times while before expires_at.
func (r *RegistryRepo) ProlongTransfer(
	ctx context.Context,
	p ProlongTransferParams,
) (ProlongTransferResult, error) {
	if err := r.ensureReady(); err != nil {
		return ProlongTransferResult{}, err
	}

	var out ProlongTransferResult
	utcNow := p.Now.UTC().Truncate(time.Microsecond)

	err := withTx(ctx, r.pool, pgx.ReadCommitted, func(txCtx context.Context, tx pgx.Tx) error {
		tr, err := r.loadTransferForUpdateTx(txCtx, tx, p.TransferID)
		if err != nil {
			return err
		}
		if tr.InitiatorUserID != p.Actor.UserID {
			return fmt.Errorf("%w: only initiator_user_id may prolong transfer %s", domain.ErrPermissionDenied, tr.ID)
		}
		if tr.Status != domain.TransferStatusPending {
			return fmt.Errorf("%w: cannot prolong transfer %s in status %s", domain.ErrFailedPrecondition, tr.ID, tr.Status)
		}
		if !tr.ExpiresAt.After(utcNow) {
			expired, expErr := r.commitLazyExpiredTransferTx(txCtx, tx, tr, p.ServiceVersion, p.ExpiredEventBuilder)
			if expErr != nil {
				return expErr
			}
			out = ProlongTransferResult{Transfer: expired, LazyExpired: true}
			return nil
		}
		if tr.ProlongationCount >= domain.MaxTransferProlongations {
			return fmt.Errorf("%w: maximum %d prolongations already used for transfer %s", domain.ErrFailedPrecondition, domain.MaxTransferProlongations, tr.ID)
		}

		newCount := tr.ProlongationCount + 1
		newExpiresAt := tr.ExpiresAt.UTC().Add(transferExpiryWallDur)
		if _, updErr := tx.Exec(txCtx, `
			UPDATE character_registry.character_transfers
			SET prolongation_count = $2,
			    last_prolonged_at = $3,
			    expires_at = $4,
			    service_version = $5
			WHERE id = $1
		`, tr.ID, newCount, utcNow, newExpiresAt, p.ServiceVersion); updErr != nil {
			return fmt.Errorf("prolong character_transfer: %w", mapPGError(updErr))
		}

		tr.ProlongationCount = newCount
		tr.LastProlongedAt = &utcNow
		tr.ExpiresAt = newExpiresAt
		tr.ServiceVersion = p.ServiceVersion

		if err := r.enqueueTransferEventTx(txCtx, tx, tr, p.ProlongedEventBuilder); err != nil {
			return err
		}

		out = ProlongTransferResult{Transfer: tr}
		return nil
	})
	return out, err
}

// DeclineTransfer allows strictly the counterparty to decline an open PENDING transfer.
func (r *RegistryRepo) DeclineTransfer(
	ctx context.Context,
	p ClosePendingTransferParams,
) (ClosePendingTransferResult, error) {
	if err := r.ensureReady(); err != nil {
		return ClosePendingTransferResult{}, err
	}

	var out ClosePendingTransferResult
	utcNow := p.Now.UTC().Truncate(time.Microsecond)

	err := withTx(ctx, r.pool, pgx.ReadCommitted, func(txCtx context.Context, tx pgx.Tx) error {
		tr, err := r.loadTransferForUpdateTx(txCtx, tx, p.TransferID)
		if err != nil {
			return err
		}
		expectedCounterparty := tr.ToUserID
		if tr.TransferType == domain.TransferTypeRequest {
			expectedCounterparty = tr.FromUserID
		}
		if p.Actor.UserID != expectedCounterparty {
			return fmt.Errorf("%w: only the counterparty may decline transfer %s", domain.ErrPermissionDenied, tr.ID)
		}
		if tr.Status != domain.TransferStatusPending {
			return fmt.Errorf("%w: cannot decline transfer %s in status %s", domain.ErrFailedPrecondition, tr.ID, tr.Status)
		}
		if !tr.ExpiresAt.After(utcNow) {
			expired, expErr := r.commitLazyExpiredTransferTx(txCtx, tx, tr, p.ServiceVersion, p.CancelledEventBuilder)
			if expErr != nil {
				return expErr
			}
			out = ClosePendingTransferResult{Transfer: expired, LazyExpired: true}
			return nil
		}

		if _, updErr := tx.Exec(txCtx, `
			UPDATE character_registry.character_transfers
			SET status = 'DECLINED',
			    service_version = $2
			WHERE id = $1
		`, tr.ID, p.ServiceVersion); updErr != nil {
			return fmt.Errorf("decline character_transfer: %w", mapPGError(updErr))
		}
		tr.Status = domain.TransferStatusDeclined
		tr.ServiceVersion = p.ServiceVersion

		if err := r.enqueueTransferEventTx(txCtx, tx, tr, p.CancelledEventBuilder); err != nil {
			return err
		}

		out = ClosePendingTransferResult{Transfer: tr}
		return nil
	})
	return out, err
}

// CancelTransfer allows strictly initiator_user_id to withdraw an open PENDING transfer.
func (r *RegistryRepo) CancelTransfer(
	ctx context.Context,
	p ClosePendingTransferParams,
) (ClosePendingTransferResult, error) {
	if err := r.ensureReady(); err != nil {
		return ClosePendingTransferResult{}, err
	}

	var out ClosePendingTransferResult
	utcNow := p.Now.UTC().Truncate(time.Microsecond)

	err := withTx(ctx, r.pool, pgx.ReadCommitted, func(txCtx context.Context, tx pgx.Tx) error {
		tr, err := r.loadTransferForUpdateTx(txCtx, tx, p.TransferID)
		if err != nil {
			return err
		}
		if tr.InitiatorUserID != p.Actor.UserID {
			return fmt.Errorf("%w: only initiator_user_id may cancel transfer %s", domain.ErrPermissionDenied, tr.ID)
		}
		if tr.Status != domain.TransferStatusPending {
			return fmt.Errorf("%w: cannot cancel transfer %s in status %s", domain.ErrFailedPrecondition, tr.ID, tr.Status)
		}
		if !tr.ExpiresAt.After(utcNow) {
			expired, expErr := r.commitLazyExpiredTransferTx(txCtx, tx, tr, p.ServiceVersion, p.CancelledEventBuilder)
			if expErr != nil {
				return expErr
			}
			out = ClosePendingTransferResult{Transfer: expired, LazyExpired: true}
			return nil
		}

		canceledTr, cErr := r.commitLazyCancelledTransferTx(txCtx, tx, tr, domain.TransferCancelInitiatorWithdrawn, utcNow, p.ServiceVersion, p.CancelledEventBuilder)
		if cErr != nil {
			return cErr
		}
		out = ClosePendingTransferResult{Transfer: canceledTr}
		return nil
	})
	return out, err
}

// RevertGroupTransfer executes managing-GM ownership restoration for the latest
// reversible COMPLETED IN_GROUP transfer inside GroupID without altering any
// biological attribute history or pregnancies (Concept §2.11.3).
func (r *RegistryRepo) RevertGroupTransfer(
	ctx context.Context,
	p RevertGroupTransferParams,
) (domain.CharacterTransfer, error) {
	if err := r.ensureReady(); err != nil {
		return domain.CharacterTransfer{}, err
	}

	var out domain.CharacterTransfer
	utcNow := p.Now.UTC().Truncate(time.Microsecond)

	err := withTx(ctx, r.pool, pgx.ReadCommitted, func(txCtx context.Context, tx pgx.Tx) error {
		tr, err := r.loadTransferForUpdateTx(txCtx, tx, p.TransferID)
		if err != nil {
			return err
		}
		if tr.TransferScope != domain.TransferScopeInGroup || tr.GroupID == nil || *tr.GroupID != p.GroupID {
			return fmt.Errorf("%w: transfer %s does not belong to IN_GROUP %s", domain.ErrFailedPrecondition, tr.ID, p.GroupID)
		}
		if tr.Status != domain.TransferStatusCompleted || !tr.IsReversible || tr.IrreversibleAt != nil {
			return fmt.Errorf("%w: transfer %s is permanently non-reversible or not COMPLETED", domain.ErrFailedPrecondition, tr.ID)
		}

		identity, err := r.loadCharacterIdentityTx(txCtx, tx, tr.CharacterID, true)
		if err != nil {
			return err
		}
		if identity.OwnerUserID == nil || *identity.OwnerUserID != tr.ToUserID {
			return fmt.Errorf("%w: LIFO guard blocked reversal because character %s is no longer owned by transferee", domain.ErrFailedPrecondition, tr.CharacterID)
		}

		var latestID uuid.UUID
		if latestErr := tx.QueryRow(txCtx, `
			SELECT id
			FROM character_registry.character_transfers
			WHERE character_id = $1
			  AND group_id = $2
			  AND transfer_scope = 'IN_GROUP'
			  AND status = 'COMPLETED'
			ORDER BY completed_at DESC, id DESC
			LIMIT 1
		`, tr.CharacterID, p.GroupID).Scan(&latestID); latestErr != nil {
			return fmt.Errorf("verify LIFO latest completed IN_GROUP transfer: %w", mapPGError(latestErr))
		}
		if latestID != tr.ID {
			return fmt.Errorf("%w: LIFO guard requires reverting newer IN_GROUP transfer %s first", domain.ErrFailedPrecondition, latestID)
		}

		if p.VerifyRevertAllowed != nil {
			if vErr := p.VerifyRevertAllowed(txCtx, tr); vErr != nil {
				return vErr
			}
		}
		if p.RestoreGroupSeat != nil {
			if sErr := p.RestoreGroupSeat(txCtx, tr); sErr != nil {
				return sErr
			}
		}

		reasonAAD := crypto.ColumnAAD(schemaName, transferTableName, transferRevertReasonCol, tr.ID.String())
		reasonEnc, err := r.keyRing.Seal(txCtx, reasonAAD, []byte(p.ReversionReason))
		if err != nil {
			return fmt.Errorf("seal reversion_reason_enc: %w", err)
		}

		var oldOwner, newOwner *uuid.UUID
		if updCharErr := tx.QueryRow(txCtx, `
			UPDATE character_registry.characters
			SET owner_user_id = $2, updated_at = now()
			WHERE id = $1 AND owner_user_id = $3
			RETURNING OLD.owner_user_id, NEW.owner_user_id
		`, tr.CharacterID, tr.FromUserID, tr.ToUserID).Scan(&oldOwner, &newOwner); updCharErr != nil {
			if errors.Is(updCharErr, pgx.ErrNoRows) {
				return fmt.Errorf("%w: character ownership changed concurrently during GM reversal", domain.ErrConflict)
			}
			return fmt.Errorf("restore character owner_user_id on reversal: %w", mapPGError(updCharErr))
		}

		if _, updTrErr := tx.Exec(txCtx, `
			UPDATE character_registry.character_transfers
			SET status = 'REVERTED',
			    is_reversible = false,
			    reverted_by_gm_id = $2,
			    reverted_at = $3,
			    reversion_reason_enc = $4,
			    service_version = $5
			WHERE id = $1
		`, tr.ID, p.Actor.UserID, utcNow, reasonEnc, p.ServiceVersion); updTrErr != nil {
			return fmt.Errorf("mark character_transfer REVERTED: %w", mapPGError(updTrErr))
		}

		tr.Status = domain.TransferStatusReverted
		tr.IsReversible = false
		gmCopy := p.Actor.UserID
		tr.RevertedByGMID = &gmCopy
		tr.RevertedAt = &utcNow
		tr.ReversionReason = p.ReversionReason
		tr.ServiceVersion = p.ServiceVersion

		if err := r.enqueueTransferEventTx(txCtx, tx, tr, p.RevertedEventBuilder); err != nil {
			return err
		}

		out = tr
		return nil
	})
	return out, err
}

// GetTransfer retrieves a single transfer after lazily finalizing overdue
// PENDING expiration if expires_at <= now.
func (r *RegistryRepo) GetTransfer(
	ctx context.Context,
	transferID uuid.UUID,
	now time.Time,
	serviceVersion string,
	expiredEventBuilder func(t domain.CharacterTransfer) (*domain.OutboxEvent, error),
) (domain.CharacterTransfer, bool, error) {
	if err := r.ensureReady(); err != nil {
		return domain.CharacterTransfer{}, false, err
	}

	var (
		out         domain.CharacterTransfer
		lazyExpired bool
	)
	utcNow := now.UTC().Truncate(time.Microsecond)

	err := withTx(ctx, r.pool, pgx.ReadCommitted, func(txCtx context.Context, tx pgx.Tx) error {
		tr, err := r.loadTransferByIDTx(txCtx, tx, transferID, false)
		if err != nil {
			return err
		}
		if tr.Status == domain.TransferStatusPending && !tr.ExpiresAt.After(utcNow) {
			locked, lockErr := r.loadTransferForUpdateTx(txCtx, tx, transferID)
			if lockErr != nil {
				return lockErr
			}
			if locked.Status == domain.TransferStatusPending && !locked.ExpiresAt.After(utcNow) {
				tr, err = r.commitLazyExpiredTransferTx(txCtx, tx, locked, serviceVersion, expiredEventBuilder)
				if err != nil {
					return err
				}
				lazyExpired = true
			} else {
				tr = locked
			}
		}
		out = tr
		return nil
	})
	return out, lazyExpired, err
}

// ListTransfers lazily finalizes overdue PENDING rows inside the requested
// filter scope and returns cursor-paginated transfers.
func (r *RegistryRepo) ListTransfers(
	ctx context.Context,
	p ListTransfersParams,
) (ListTransfersResult, error) {
	cursorUUID, normalizedSize, err := r.preparePagination(p.Cursor, p.PageSize)
	if err != nil {
		return ListTransfersResult{}, err
	}

	var out ListTransfersResult
	utcNow := p.Now.UTC().Truncate(time.Microsecond)

	err = withTx(ctx, r.pool, pgx.ReadCommitted, func(txCtx context.Context, tx pgx.Tx) error {
		whereClause, args, buildErr := buildTransferListFilter(p)
		if buildErr != nil {
			return buildErr
		}

		expCount, expErr := r.expireOverduePendingTx(txCtx, tx, utcNow, p.ServiceVersion, "AND "+whereClause, args, p.CancelledEventBuilder)
		if expErr != nil {
			return expErr
		}
		out.ExpiredCount = expCount

		var statusClause string
		queryArgs := append([]any{}, args...)
		if p.StatusFilter != nil && p.StatusFilter.Valid() {
			queryArgs = append(queryArgs, string(*p.StatusFilter))
			statusClause = fmt.Sprintf(" AND t.status = $%d", len(queryArgs))
		}
		var cursorClause string
		if cursorUUID != nil {
			queryArgs = append(queryArgs, *cursorUUID)
			cursorClause = fmt.Sprintf(" AND t.id > $%d", len(queryArgs))
		}
		queryArgs = append(queryArgs, normalizedSize+1)
		limitPlaceholder := fmt.Sprintf("$%d", len(queryArgs))

		listSQL := fmt.Sprintf(`
			SELECT t.id, t.character_id, c.name_enc, t.transfer_type, t.transfer_scope, t.group_id,
			       t.from_user_id, t.to_user_id, t.initiator_user_id, t.status, t.cancellation_reason,
			       t.from_user_accepted_at, t.to_user_accepted_at, t.prolongation_count,
			       t.last_prolonged_at, t.expires_at, t.completed_at, t.is_reversible,
			       t.irreversible_at, t.reverted_by_gm_id, t.reverted_at,
			       t.reversion_reason_enc, t.note_enc, t.service_version, t.created_at
			FROM character_registry.character_transfers t
			JOIN character_registry.characters c ON c.id = t.character_id
			WHERE %s%s%s
			ORDER BY t.id ASC
			LIMIT %s
		`, whereClause, statusClause, cursorClause, limitPlaceholder)

		rows, qErr := tx.Query(txCtx, listSQL, queryArgs...)
		if qErr != nil {
			return fmt.Errorf("list character transfers: %w", mapPGError(qErr))
		}
		var rawRows []rawTransferRow
		for rows.Next() {
			rr, sErr := scanTransferRow(rows)
			if sErr != nil {
				rows.Close()
				return sErr
			}
			rawRows = append(rawRows, rr)
		}
		if rErr := rows.Err(); rErr != nil {
			rows.Close()
			return rErr
		}
		rows.Close()

		if len(rawRows) > normalizedSize {
			out.HasMore = true
			rawRows = rawRows[:normalizedSize]
			out.NextCursor = rawRows[len(rawRows)-1].id.String()
		}

		transfers := make([]domain.CharacterTransfer, 0, len(rawRows))
		for _, rr := range rawRows {
			tr, decErr := r.decryptTransferRow(txCtx, rr)
			if decErr != nil {
				return decErr
			}
			transfers = append(transfers, tr)
		}
		out.Transfers = transfers
		return nil
	})
	return out, err
}

// SealGroupTransfersIrreversible idempotently seals all COMPLETED IN_GROUP
// transfers for GroupID permanently non-reversible and cancels open PENDING
// offers with GROUP_ENDED upon Group archival (Concept §2.11.3).
func (r *RegistryRepo) SealGroupTransfersIrreversible(
	ctx context.Context,
	p SealGroupTransfersParams,
) (domain.SealGroupTransfersResult, error) {
	if err := r.ensureReady(); err != nil {
		return domain.SealGroupTransfersResult{}, err
	}
	if p.GroupID.IsNil() {
		return domain.SealGroupTransfersResult{}, fmt.Errorf("%w: group_id is required", domain.ErrInvalidArgument)
	}

	var res domain.SealGroupTransfersResult
	archivedAt := p.ArchivedAt.UTC().Truncate(time.Microsecond)

	err := withTx(ctx, r.pool, pgx.ReadCommitted, func(txCtx context.Context, tx pgx.Tx) error {
		sealTag, sealErr := tx.Exec(txCtx, `
			UPDATE character_registry.character_transfers
			SET is_reversible = false,
			    irreversible_at = COALESCE(irreversible_at, $2),
			    service_version = $3
			WHERE group_id = $1
			  AND transfer_scope = 'IN_GROUP'
			  AND status = 'COMPLETED'
			  AND is_reversible = true
		`, p.GroupID, archivedAt, p.ServiceVersion)
		if sealErr != nil {
			return fmt.Errorf("seal completed IN_GROUP transfers irreversible: %w", mapPGError(sealErr))
		}
		res.SealedTransferCount = int32(sealTag.RowsAffected()) //nolint:gosec // Bounded by Group transfer cardinality.

		cancelRows, cErr := tx.Query(txCtx, `
			UPDATE character_registry.character_transfers
			SET status = 'CANCELLED',
			    cancellation_reason = 'GROUP_ENDED',
			    service_version = $2
			WHERE group_id = $1
			  AND transfer_scope = 'IN_GROUP'
			  AND status = 'PENDING'
			RETURNING id, character_id, group_id, transfer_type, transfer_scope,
			          from_user_id, to_user_id, initiator_user_id, expires_at, created_at
		`, p.GroupID, p.ServiceVersion)
		if cErr != nil {
			return fmt.Errorf("cancel pending IN_GROUP transfers on archive: %w", mapPGError(cErr))
		}
		var cancelledList []domain.CharacterTransfer
		for cancelRows.Next() {
			var (
				tr          domain.CharacterTransfer
				tType, tScp string
			)
			if scanErr := cancelRows.Scan(
				&tr.ID, &tr.CharacterID, &tr.GroupID, &tType, &tScp,
				&tr.FromUserID, &tr.ToUserID, &tr.InitiatorUserID, &tr.ExpiresAt, &tr.CreatedAt,
			); scanErr != nil {
				cancelRows.Close()
				return fmt.Errorf("scan group-ended canceled transfer: %w", scanErr)
			}
			tr.TransferType = domain.TransferType(tType)
			tr.TransferScope = domain.TransferScope(tScp)
			tr.Status = domain.TransferStatusCancelled
			tr.CancellationReason = domain.TransferCancelGroupEnded
			tr.ServiceVersion = p.ServiceVersion
			cancelledList = append(cancelledList, tr)
		}
		if rErr := cancelRows.Err(); rErr != nil {
			cancelRows.Close()
			return rErr
		}
		cancelRows.Close()

		res.CancelledPendingCount = int32(len(cancelledList)) //nolint:gosec // Bounded by Group transfer cardinality.
		for _, tr := range cancelledList {
			if err := r.enqueueTransferEventTx(txCtx, tx, tr, p.CancelledEventBuilder); err != nil {
				return err
			}
		}

		if (res.SealedTransferCount > 0 || res.CancelledPendingCount > 0) && p.SealedEventBuilder != nil {
			evt, bErr := p.SealedEventBuilder(p.GroupID, res.SealedTransferCount, res.CancelledPendingCount, archivedAt)
			if bErr != nil {
				return bErr
			}
			if evt != nil {
				if _, enqErr := r.outbox.enqueue(txCtx, tx, *evt); enqErr != nil {
					return enqErr
				}
			}
		}
		return nil
	})
	return res, err
}

// CancelPendingTransfersForUser idempotently cancels all open PENDING
// transfers involving userID with USER_INACTIVE upon user.banned or GDPR
// processing restriction events.
func (r *RegistryRepo) CancelPendingTransfersForUser(
	ctx context.Context,
	userID uuid.UUID,
	serviceVersion string,
	cancelledEventBuilder func(t domain.CharacterTransfer) (*domain.OutboxEvent, error),
) (int, error) {
	if err := r.ensureReady(); err != nil {
		return 0, err
	}
	if userID.IsNil() {
		return 0, fmt.Errorf("%w: user_id is required", domain.ErrInvalidArgument)
	}

	var count int
	err := withTx(ctx, r.pool, pgx.ReadCommitted, func(txCtx context.Context, tx pgx.Tx) error {
		rows, qErr := tx.Query(txCtx, `
			UPDATE character_registry.character_transfers
			SET status = 'CANCELLED',
			    cancellation_reason = 'USER_INACTIVE',
			    service_version = $2
			WHERE status = 'PENDING'
			  AND (from_user_id = $1 OR to_user_id = $1)
			RETURNING id, character_id, group_id, transfer_type, transfer_scope,
			          from_user_id, to_user_id, initiator_user_id, expires_at, created_at
		`, userID, serviceVersion)
		if qErr != nil {
			return fmt.Errorf("cancel pending transfers for inactive user: %w", mapPGError(qErr))
		}
		var list []domain.CharacterTransfer
		for rows.Next() {
			var (
				tr          domain.CharacterTransfer
				tType, tScp string
			)
			if scanErr := rows.Scan(
				&tr.ID, &tr.CharacterID, &tr.GroupID, &tType, &tScp,
				&tr.FromUserID, &tr.ToUserID, &tr.InitiatorUserID, &tr.ExpiresAt, &tr.CreatedAt,
			); scanErr != nil {
				rows.Close()
				return fmt.Errorf("scan user-inactive canceled transfer: %w", scanErr)
			}
			tr.TransferType = domain.TransferType(tType)
			tr.TransferScope = domain.TransferScope(tScp)
			tr.Status = domain.TransferStatusCancelled
			tr.CancellationReason = domain.TransferCancelUserInactive
			tr.ServiceVersion = serviceVersion
			list = append(list, tr)
		}
		if rErr := rows.Err(); rErr != nil {
			rows.Close()
			return rErr
		}
		rows.Close()

		count = len(list)
		for _, tr := range list {
			if err := r.enqueueTransferEventTx(txCtx, tx, tr, cancelledEventBuilder); err != nil {
				return err
			}
		}
		return nil
	})
	return count, err
}

// ExpireOverdueTransfers transitions up to limit overdue PENDING transfers
// to EXPIRED and enqueues character.transfer.cancelled outbox events.
func (r *RegistryRepo) ExpireOverdueTransfers(
	ctx context.Context,
	now time.Time,
	limit int,
	serviceVersion string,
	expiredEventBuilder func(t domain.CharacterTransfer) (*domain.OutboxEvent, error),
) (int, error) {
	if err := r.ensureReady(); err != nil {
		return 0, err
	}
	if limit <= 0 {
		limit = 50
	}
	var count int
	utcNow := now.UTC().Truncate(time.Microsecond)
	err := withTx(ctx, r.pool, pgx.ReadCommitted, func(txCtx context.Context, tx pgx.Tx) error {
		var expErr error
		count, expErr = r.expireOverduePendingTx(txCtx, tx, utcNow, serviceVersion, fmt.Sprintf(`AND t.id IN (
			SELECT id FROM character_registry.character_transfers
			WHERE status = 'PENDING' AND expires_at <= $1
			ORDER BY expires_at ASC, id ASC
			LIMIT %d
			FOR UPDATE SKIP LOCKED
		)`, limit), nil, expiredEventBuilder)
		return expErr
	})
	return count, err
}

func buildTransferListFilter(p ListTransfersParams) (string, []any, error) {
	scope := p.FilterScope
	if scope == "" {
		scope = domain.TransferFilterAllUser
	}
	switch scope {
	case domain.TransferFilterInbox:
		return `((t.transfer_type = 'GIFT' AND t.to_user_id = $3) OR (t.transfer_type = 'REQUEST' AND t.from_user_id = $3))`,
			[]any{p.Actor.UserID}, nil
	case domain.TransferFilterOutbox:
		return `t.initiator_user_id = $3`, []any{p.Actor.UserID}, nil
	case domain.TransferFilterAllUser:
		return `(t.from_user_id = $3 OR t.to_user_id = $3)`, []any{p.Actor.UserID}, nil
	case domain.TransferFilterGroupGM:
		if p.GroupID == nil || p.GroupID.IsNil() {
			return "", nil, fmt.Errorf("%w: group_id is required for GROUP_GM transfer filter", domain.ErrInvalidArgument)
		}
		return `(t.transfer_scope = 'IN_GROUP' AND t.group_id = $3)`, []any{*p.GroupID}, nil
	default:
		return "", nil, fmt.Errorf("%w: unsupported transfer filter scope %q", domain.ErrInvalidArgument, scope)
	}
}

func (r *RegistryRepo) expireOverduePendingTx(
	ctx context.Context,
	tx pgx.Tx,
	utcNow time.Time,
	serviceVersion string,
	extraPredicate string,
	extraArgs []any,
	expiredEventBuilder func(t domain.CharacterTransfer) (*domain.OutboxEvent, error),
) (int, error) {
	args := make([]any, 0, 2+len(extraArgs))
	args = append(args, utcNow, serviceVersion)
	args = append(args, extraArgs...)

	query := fmt.Sprintf(`
		UPDATE character_registry.character_transfers t
		SET status = 'EXPIRED',
		    service_version = $2
		WHERE t.status = 'PENDING'
		  AND t.expires_at <= $1
		  %s
		RETURNING t.id, t.character_id, t.group_id, t.transfer_type, t.transfer_scope,
		          t.from_user_id, t.to_user_id, t.initiator_user_id, t.expires_at, t.created_at
	`, extraPredicate)

	rows, err := tx.Query(ctx, query, args...)
	if err != nil {
		return 0, fmt.Errorf("lazily expire overdue transfers: %w", mapPGError(err))
	}
	var list []domain.CharacterTransfer
	for rows.Next() {
		var (
			tr          domain.CharacterTransfer
			tType, tScp string
		)
		if scanErr := rows.Scan(
			&tr.ID, &tr.CharacterID, &tr.GroupID, &tType, &tScp,
			&tr.FromUserID, &tr.ToUserID, &tr.InitiatorUserID, &tr.ExpiresAt, &tr.CreatedAt,
		); scanErr != nil {
			rows.Close()
			return 0, fmt.Errorf("scan lazily expired transfer: %w", scanErr)
		}
		tr.TransferType = domain.TransferType(tType)
		tr.TransferScope = domain.TransferScope(tScp)
		tr.Status = domain.TransferStatusExpired
		tr.ServiceVersion = serviceVersion
		list = append(list, tr)
	}
	if rErr := rows.Err(); rErr != nil {
		rows.Close()
		return 0, rErr
	}
	rows.Close()

	for _, tr := range list {
		if err := r.enqueueTransferEventTx(ctx, tx, tr, expiredEventBuilder); err != nil {
			return 0, err
		}
	}
	return len(list), nil
}

func (r *RegistryRepo) enqueueTransferEventTx(
	ctx context.Context,
	tx pgx.Tx,
	tr domain.CharacterTransfer,
	builder func(t domain.CharacterTransfer) (*domain.OutboxEvent, error),
) error {
	if builder == nil {
		return nil
	}
	evt, err := builder(tr)
	if err != nil {
		return err
	}
	if evt == nil {
		return nil
	}
	_, err = r.outbox.enqueue(ctx, tx, *evt)
	return err
}

func (r *RegistryRepo) commitLazyExpiredTransferTx(
	ctx context.Context,
	tx pgx.Tx,
	tr domain.CharacterTransfer,
	serviceVersion string,
	expiredEventBuilder func(t domain.CharacterTransfer) (*domain.OutboxEvent, error),
) (domain.CharacterTransfer, error) {
	if _, err := tx.Exec(ctx, `
		UPDATE character_registry.character_transfers
		SET status = 'EXPIRED',
		    service_version = $2
		WHERE id = $1 AND status = 'PENDING'
	`, tr.ID, serviceVersion); err != nil {
		return domain.CharacterTransfer{}, fmt.Errorf("mark transfer EXPIRED: %w", mapPGError(err))
	}
	tr.Status = domain.TransferStatusExpired
	tr.ServiceVersion = serviceVersion
	if err := r.enqueueTransferEventTx(ctx, tx, tr, expiredEventBuilder); err != nil {
		return domain.CharacterTransfer{}, err
	}
	return tr, nil
}

func (r *RegistryRepo) commitLazyCancelledTransferTx(
	ctx context.Context,
	tx pgx.Tx,
	tr domain.CharacterTransfer,
	reason domain.TransferCancellationReason,
	_ time.Time,
	serviceVersion string,
	cancelledEventBuilder func(t domain.CharacterTransfer) (*domain.OutboxEvent, error),
) (domain.CharacterTransfer, error) {
	if _, err := tx.Exec(ctx, `
		UPDATE character_registry.character_transfers
		SET status = 'CANCELLED',
		    cancellation_reason = $2,
		    service_version = $3
		WHERE id = $1 AND status = 'PENDING'
	`, tr.ID, string(reason), serviceVersion); err != nil {
		return domain.CharacterTransfer{}, fmt.Errorf("mark transfer CANCELED: %w", mapPGError(err))
	}
	tr.Status = domain.TransferStatusCancelled
	tr.CancellationReason = reason
	tr.ServiceVersion = serviceVersion
	if err := r.enqueueTransferEventTx(ctx, tx, tr, cancelledEventBuilder); err != nil {
		return domain.CharacterTransfer{}, err
	}
	return tr, nil
}

func (r *RegistryRepo) loadTransferForUpdateTx(ctx context.Context, tx pgx.Tx, transferID uuid.UUID) (domain.CharacterTransfer, error) {
	return r.loadTransferByIDTx(ctx, tx, transferID, true)
}

func (r *RegistryRepo) loadTransferByIDTx(ctx context.Context, tx pgx.Tx, transferID uuid.UUID, forUpdate bool) (domain.CharacterTransfer, error) {
	query := `
		SELECT t.id, t.character_id, c.name_enc, t.transfer_type, t.transfer_scope, t.group_id,
		       t.from_user_id, t.to_user_id, t.initiator_user_id, t.status, t.cancellation_reason,
		       t.from_user_accepted_at, t.to_user_accepted_at, t.prolongation_count,
		       t.last_prolonged_at, t.expires_at, t.completed_at, t.is_reversible,
		       t.irreversible_at, t.reverted_by_gm_id, t.reverted_at,
		       t.reversion_reason_enc, t.note_enc, t.service_version, t.created_at
		FROM character_registry.character_transfers t
		JOIN character_registry.characters c ON c.id = t.character_id
		WHERE t.id = $1
	`
	if forUpdate {
		query += ` FOR UPDATE OF t`
	}
	rr, err := scanTransferRow(tx.QueryRow(ctx, query, transferID))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.CharacterTransfer{}, fmt.Errorf("%w: character_transfer %s not found", domain.ErrNotFound, transferID)
		}
		return domain.CharacterTransfer{}, fmt.Errorf("load character_transfer %s: %w", transferID, mapPGError(err))
	}
	return r.decryptTransferRow(ctx, rr)
}

func scanTransferRow(row pgx.Row) (rawTransferRow, error) {
	var rr rawTransferRow
	err := row.Scan(
		&rr.id, &rr.characterID, &rr.characterNameEnc, &rr.transferType, &rr.transferScope, &rr.groupID,
		&rr.fromUserID, &rr.toUserID, &rr.initiatorUserID, &rr.status, &rr.cancellationReason,
		&rr.fromAcceptedAt, &rr.toAcceptedAt, &rr.prolongationCount,
		&rr.lastProlongedAt, &rr.expiresAt, &rr.completedAt, &rr.isReversible,
		&rr.irreversibleAt, &rr.revertedByGMID, &rr.revertedAt,
		&rr.reversionReasonEnc, &rr.noteEnc, &rr.serviceVersion, &rr.createdAt,
	)
	return rr, err
}

func (r *RegistryRepo) decryptTransferRow(ctx context.Context, rr rawTransferRow) (domain.CharacterTransfer, error) {
	var charName string
	if len(rr.characterNameEnc) > 0 {
		plain, err := r.keyRing.Open(ctx, crypto.ColumnAAD(schemaName, "characters", "name_enc", rr.characterID.String()), rr.characterNameEnc)
		if err != nil {
			return domain.CharacterTransfer{}, fmt.Errorf("decrypt transfer character name %s: %w", rr.characterID, err)
		}
		charName = string(plain)
	}
	var note string
	if len(rr.noteEnc) > 0 {
		plain, err := r.keyRing.Open(ctx, crypto.ColumnAAD(schemaName, transferTableName, transferNoteCol, rr.id.String()), rr.noteEnc)
		if err != nil {
			return domain.CharacterTransfer{}, fmt.Errorf("decrypt transfer note_enc %s: %w", rr.id, err)
		}
		note = string(plain)
	}
	var revReason string
	if len(rr.reversionReasonEnc) > 0 {
		plain, err := r.keyRing.Open(ctx, crypto.ColumnAAD(schemaName, transferTableName, transferRevertReasonCol, rr.id.String()), rr.reversionReasonEnc)
		if err != nil {
			return domain.CharacterTransfer{}, fmt.Errorf("decrypt transfer reversion_reason_enc %s: %w", rr.id, err)
		}
		revReason = string(plain)
	}

	var cancelReason domain.TransferCancellationReason
	if rr.cancellationReason != nil {
		cancelReason = domain.TransferCancellationReason(*rr.cancellationReason)
	}

	return domain.CharacterTransfer{
		ID:                 rr.id,
		CharacterID:        rr.characterID,
		CharacterName:      charName,
		TransferType:       domain.TransferType(rr.transferType),
		TransferScope:      domain.TransferScope(rr.transferScope),
		GroupID:            rr.groupID,
		FromUserID:         rr.fromUserID,
		ToUserID:           rr.toUserID,
		InitiatorUserID:    rr.initiatorUserID,
		Status:             domain.TransferStatus(rr.status),
		CancellationReason: cancelReason,
		FromUserAcceptedAt: rr.fromAcceptedAt,
		ToUserAcceptedAt:   rr.toAcceptedAt,
		ProlongationCount:  rr.prolongationCount,
		LastProlongedAt:    rr.lastProlongedAt,
		ExpiresAt:          rr.expiresAt.UTC(),
		CompletedAt:        rr.completedAt,
		IsReversible:       rr.isReversible,
		IrreversibleAt:     rr.irreversibleAt,
		RevertedByGMID:     rr.revertedByGMID,
		RevertedAt:         rr.revertedAt,
		ReversionReason:    revReason,
		Note:               note,
		ServiceVersion:     rr.serviceVersion,
		CreatedAt:          rr.createdAt.UTC(),
	}, nil
}

func loadActiveParticipationsTx(ctx context.Context, tx pgx.Tx, charID uuid.UUID) ([]domain.GroupParticipation, error) {
	rows, err := tx.Query(ctx, `
		SELECT id, group_id, character_id, participation_role, simulation_mode,
		       activated_by_user_id, entry_sim_date, exit_sim_date, status, created_at
		FROM character_registry.group_character_participations
		WHERE character_id = $1 AND status = 'ACTIVE'
		ORDER BY id ASC
	`, charID)
	if err != nil {
		return nil, fmt.Errorf("load active group participations: %w", mapPGError(err))
	}
	defer rows.Close()

	var out []domain.GroupParticipation
	for rows.Next() {
		var (
			gp               domain.GroupParticipation
			role, mode, stat string
		)
		if scanErr := rows.Scan(
			&gp.ID, &gp.GroupID, &gp.CharacterID, &role, &mode,
			&gp.ActivatedByUserID, &gp.EntrySimDate, &gp.ExitSimDate, &stat, &gp.CreatedAt,
		); scanErr != nil {
			return nil, fmt.Errorf("scan active participation: %w", scanErr)
		}
		gp.ParticipationRole = domain.ParticipationRole(role)
		gp.SimulationMode = domain.SimulationMode(mode)
		gp.Status = domain.ParticipationStatus(stat)
		out = append(out, gp)
	}
	return out, rows.Err()
}

// MarshalSeatSnapshotJSON encodes prior_group_seat_snapshot_enc audit metadata.
func MarshalSeatSnapshotJSON(groupID, charID, fromUserID, toUserID uuid.UUID, transferID uuid.UUID, isReversal bool, at time.Time) ([]byte, error) {
	return json.Marshal(struct {
		GroupID     string `json:"group_id"`
		CharacterID string `json:"character_id"`
		FromUserID  string `json:"from_user_id"`
		ToUserID    string `json:"to_user_id"`
		TransferID  string `json:"transfer_id"`
		IsReversal  bool   `json:"is_reversible_handoff"`
		SyncedAtUTC string `json:"synced_at_utc"`
	}{
		GroupID:     groupID.String(),
		CharacterID: charID.String(),
		FromUserID:  fromUserID.String(),
		ToUserID:    toUserID.String(),
		TransferID:  transferID.String(),
		IsReversal:  isReversal,
		SyncedAtUTC: at.UTC().Format(time.RFC3339Nano),
	})
}
