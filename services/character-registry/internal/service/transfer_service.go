// SPDX-License-Identifier: BSD-3-Clause

package service

import (
	"context"
	"fmt"
	"time"

	useradminv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/useradmin/v1"
	"github.com/ladrost/princesspink/libs/uuid"
	"github.com/ladrost/princesspink/services/character-registry/internal/domain"
	"github.com/ladrost/princesspink/services/character-registry/internal/repository"
)

const (
	groupStatusLobby      = "GROUP_STATUS_LOBBY"
	groupStatusPausedNoGM = "GROUP_STATUS_PAUSED_NO_GM"
	groupStatusArchived   = "GROUP_STATUS_ARCHIVED"
)

// InitiateTransfer creates an asynchronous PENDING GIFT or REQUEST offer after
// verifying active PLAYER/GAME_MASTER eligibility of both parties, chat.user_blocks
// (for REQUEST), and authoritative IN_GROUP vs. OUTSIDE_GROUP context.
func (s *RegistryService) InitiateTransfer(
	ctx context.Context,
	cmd InitiateTransferCommand,
) (domain.CharacterTransfer, error) {
	if err := s.ensureReady(); err != nil {
		return domain.CharacterTransfer{}, err
	}
	if cmd.CharacterID.IsNil() || cmd.CounterpartyUserID.IsNil() {
		return domain.CharacterTransfer{}, fmt.Errorf("%w: character_id and counterparty_user_id are required", domain.ErrInvalidArgument)
	}
	if !cmd.TransferType.Valid() {
		return domain.CharacterTransfer{}, fmt.Errorf("%w: transfer_type must be GIFT or REQUEST", domain.ErrInvalidArgument)
	}
	if cmd.Actor.UserID == cmd.CounterpartyUserID {
		return domain.CharacterTransfer{}, fmt.Errorf("%w: cannot initiate transfer to yourself", domain.ErrInvalidArgument)
	}
	safeNote, err := domain.ValidateSafeRationale("note", cmd.Note, domain.MaxAdjustmentReasonRunes, false)
	if err != nil {
		return domain.CharacterTransfer{}, err
	}

	if authErr := s.authorizeGameplayAction(ctx, cmd.Actor, useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_CHARACTER_TRANSFER_MUTATE, nil, &cmd.CharacterID, false); authErr != nil {
		return domain.CharacterTransfer{}, authErr
	}
	if cpErr := s.verifyActiveGameplayUser(ctx, cmd.CounterpartyUserID, cmd.Actor.CorrelationID); cpErr != nil {
		return domain.CharacterTransfer{}, cpErr
	}

	if cmd.TransferType == domain.TransferTypeRequest {
		blocked, blkErr := s.chatBlocks.CheckUsersBlocked(ctx, cmd.Actor.UserID, cmd.CounterpartyUserID, cmd.Actor.CorrelationID)
		if blkErr != nil {
			return domain.CharacterTransfer{}, blkErr
		}
		if blocked {
			return domain.CharacterTransfer{}, fmt.Errorf("%w: character transfer REQUEST blocked by chat.user_blocks", domain.ErrPermissionDenied)
		}
	}

	now := s.clock.Now().UTC()
	created, expiredOld, err := s.store.InitiateTransfer(ctx, repository.InitiateTransferParams{
		Actor:                     cmd.Actor,
		CharacterID:               cmd.CharacterID,
		TransferType:              cmd.TransferType,
		CounterpartyUserID:        cmd.CounterpartyUserID,
		Note:                      safeNote,
		Now:                       now,
		MaxPendingRequestsPerUser: s.maxPendingRequests,
		PostDeclineCooldown:       s.postDeclineCooldown,
		ServiceVersion:            s.serviceVersion,
		ResolveGroupContext: func(rCtx context.Context, identity domain.CharacterIdentity, activeParts []domain.GroupParticipation) (repository.TransferGroupContext, error) {
			gCtx, pausedActivePC, _, rErr := s.resolveTransferGroupContext(rCtx, identity, activeParts, cmd.Actor.CorrelationID)
			if rErr != nil {
				return repository.TransferGroupContext{}, rErr
			}
			if pausedActivePC {
				return repository.TransferGroupContext{}, fmt.Errorf("%w: new active-PC transfers are paused while Group %s is PAUSED_NO_GM", domain.ErrFailedPrecondition, gCtx.GroupID)
			}
			return gCtx, nil
		},
		InitiatedEventBuilder: func(t domain.CharacterTransfer) (*domain.OutboxEvent, error) {
			return buildTransferInitiatedOutboxEvent(ctx, t, cmd.Actor.CorrelationID, s.serviceVersion)
		},
		ExpiredEventBuilder: func(t domain.CharacterTransfer) (*domain.OutboxEvent, error) {
			return buildTransferClosedOutboxEvent(ctx, t, now, cmd.Actor.CorrelationID, s.serviceVersion)
		},
	})
	if err != nil {
		return domain.CharacterTransfer{}, err
	}
	if expiredOld || created.ID != uuid.Nil {
		s.notifyOutbox()
	}
	return created, nil
}

// AcceptTransfer confirms explicit counterparty acceptance prior to the 7d UTC
// expiry, re-verifies Group context and party account status, coordinates any
// active Group character seat hand-off, and updates character ownership atomically.
func (s *RegistryService) AcceptTransfer(
	ctx context.Context,
	cmd AcceptTransferCommand,
) (domain.CharacterTransfer, error) {
	if err := s.ensureReady(); err != nil {
		return domain.CharacterTransfer{}, err
	}
	if cmd.TransferID.IsNil() {
		return domain.CharacterTransfer{}, fmt.Errorf("%w: transfer_id is required", domain.ErrInvalidArgument)
	}
	if cmd.ExpectedScope != nil && !cmd.ExpectedScope.Valid() {
		return domain.CharacterTransfer{}, fmt.Errorf("%w: invalid expected_transfer_scope", domain.ErrInvalidArgument)
	}
	if authErr := s.authorizeGameplayAction(ctx, cmd.Actor, useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_CHARACTER_TRANSFER_MUTATE, nil, &cmd.TransferID, false); authErr != nil {
		return domain.CharacterTransfer{}, authErr
	}

	now := s.clock.Now().UTC()
	res, err := s.store.AcceptTransfer(ctx, repository.AcceptTransferParams{
		Actor:          cmd.Actor,
		TransferID:     cmd.TransferID,
		ExpectedScope:  cmd.ExpectedScope,
		Now:            now,
		ServiceVersion: s.serviceVersion,
		VerifyAcceptContext: func(vCtx context.Context, tr domain.CharacterTransfer, identity domain.CharacterIdentity, activeParts []domain.GroupParticipation) (domain.TransferCancellationReason, error) {
			otherParty := tr.FromUserID
			if tr.TransferType == domain.TransferTypeRequest {
				otherParty = tr.ToUserID
			}
			dec, authErr := s.authz.AuthorizeAction(vCtx, domain.Actor{
				UserID:        otherParty,
				Role:          domain.RolePlayer,
				CorrelationID: cmd.Actor.CorrelationID,
			}, useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_CHARACTER_TRANSFER_MUTATE, nil, nil, false)
			if authErr != nil {
				return "", authErr
			}
			if !dec.Allowed {
				return domain.TransferCancelUserInactive, nil
			}

			gCtx, pausedActivePC, specificGroupArchived, rErr := s.resolveTransferGroupContext(vCtx, identity, activeParts, cmd.Actor.CorrelationID)
			if rErr != nil {
				return domain.TransferCancelContextChanged, nil
			}
			if tr.TransferScope == domain.TransferScopeInGroup {
				if tr.GroupID == nil {
					return domain.TransferCancelContextChanged, nil
				}
				if specificGroupArchived(*tr.GroupID) {
					return domain.TransferCancelGroupEnded, nil
				}
				if pausedActivePC {
					return "", fmt.Errorf("%w: active-PC transfer paused while Group %s is PAUSED_NO_GM", domain.ErrFailedPrecondition, tr.GroupID)
				}
				if gCtx.Scope != domain.TransferScopeInGroup || gCtx.GroupID == nil || *gCtx.GroupID != *tr.GroupID {
					return domain.TransferCancelContextChanged, nil
				}
				return "", nil
			}
			if gCtx.Scope != domain.TransferScopeOutsideGroup {
				return domain.TransferCancelContextChanged, nil
			}
			return "", nil
		},
		SyncGroupSeat: func(sCtx context.Context, tr domain.CharacterTransfer) ([]byte, error) {
			if tr.GroupID == nil {
				return nil, nil
			}
			return s.groupSeat.TransferGroupCharacterSeat(sCtx, cmd.Actor, *tr.GroupID, tr.CharacterID, tr.FromUserID, tr.ToUserID, tr.ID, false)
		},
		CompletedEventBuilder: func(t domain.CharacterTransfer) (*domain.OutboxEvent, error) {
			return buildTransferCompletedOutboxEvent(ctx, t, cmd.Actor.CorrelationID, s.serviceVersion)
		},
		CancelledEventBuilder: func(t domain.CharacterTransfer) (*domain.OutboxEvent, error) {
			return buildTransferClosedOutboxEvent(ctx, t, now, cmd.Actor.CorrelationID, s.serviceVersion)
		},
	})
	if err != nil {
		return domain.CharacterTransfer{}, err
	}

	s.notifyOutbox()
	if res.LazyExpired {
		return domain.CharacterTransfer{}, fmt.Errorf("%w: transfer %s expired past 7-day UTC deadline", domain.ErrFailedPrecondition, cmd.TransferID)
	}
	if res.CancellationReason != "" {
		return domain.CharacterTransfer{}, fmt.Errorf("%w: transfer %s was automatically canceled (%s)", domain.ErrFailedPrecondition, cmd.TransferID, res.CancellationReason)
	}
	return res.Transfer, nil
}

func (s *RegistryService) authorizeTransferMutationAction(ctx context.Context, cmd TransferActionCommand) error {
	if err := s.ensureReady(); err != nil {
		return err
	}
	if cmd.TransferID.IsNil() {
		return fmt.Errorf("%w: transfer_id is required", domain.ErrInvalidArgument)
	}
	return s.authorizeGameplayAction(ctx, cmd.Actor, useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_CHARACTER_TRANSFER_MUTATE, nil, &cmd.TransferID, false)
}

func (s *RegistryService) runClosePendingTransfer(
	ctx context.Context,
	cmd TransferActionCommand,
	execFn func(context.Context, repository.ClosePendingTransferParams) (repository.ClosePendingTransferResult, error),
) (domain.CharacterTransfer, error) {
	if err := s.authorizeTransferMutationAction(ctx, cmd); err != nil {
		return domain.CharacterTransfer{}, err
	}
	now := s.clock.Now().UTC()
	res, err := execFn(ctx, repository.ClosePendingTransferParams{
		Actor:          cmd.Actor,
		TransferID:     cmd.TransferID,
		Now:            now,
		ServiceVersion: s.serviceVersion,
		CancelledEventBuilder: func(t domain.CharacterTransfer) (*domain.OutboxEvent, error) {
			return buildTransferClosedOutboxEvent(ctx, t, now, cmd.Actor.CorrelationID, s.serviceVersion)
		},
	})
	if err != nil {
		return domain.CharacterTransfer{}, err
	}
	s.notifyOutbox()
	if res.LazyExpired {
		return domain.CharacterTransfer{}, fmt.Errorf("%w: transfer %s already expired", domain.ErrFailedPrecondition, cmd.TransferID)
	}
	return res.Transfer, nil
}

// ProlongTransfer allows strictly initiator_user_id to extend an open PENDING
// offer by +7 UTC days up to 3 times while before expires_at.
func (s *RegistryService) ProlongTransfer(
	ctx context.Context,
	cmd TransferActionCommand,
) (domain.CharacterTransfer, error) {
	if err := s.authorizeTransferMutationAction(ctx, cmd); err != nil {
		return domain.CharacterTransfer{}, err
	}

	now := s.clock.Now().UTC()
	res, err := s.store.ProlongTransfer(ctx, repository.ProlongTransferParams{
		Actor:          cmd.Actor,
		TransferID:     cmd.TransferID,
		Now:            now,
		ServiceVersion: s.serviceVersion,
		ProlongedEventBuilder: func(t domain.CharacterTransfer) (*domain.OutboxEvent, error) {
			return buildTransferProlongedOutboxEvent(ctx, t, now, cmd.Actor.CorrelationID, s.serviceVersion)
		},
		ExpiredEventBuilder: func(t domain.CharacterTransfer) (*domain.OutboxEvent, error) {
			return buildTransferClosedOutboxEvent(ctx, t, now, cmd.Actor.CorrelationID, s.serviceVersion)
		},
	})
	if err != nil {
		return domain.CharacterTransfer{}, err
	}
	s.notifyOutbox()
	if res.LazyExpired {
		return domain.CharacterTransfer{}, fmt.Errorf("%w: expired transfer %s cannot be prolonged", domain.ErrFailedPrecondition, cmd.TransferID)
	}
	return res.Transfer, nil
}

// DeclineTransfer allows strictly the counterparty to decline an open PENDING offer.
func (s *RegistryService) DeclineTransfer(
	ctx context.Context,
	cmd TransferActionCommand,
) (domain.CharacterTransfer, error) {
	return s.runClosePendingTransfer(ctx, cmd, s.store.DeclineTransfer)
}

// CancelTransfer allows strictly initiator_user_id to withdraw an open PENDING offer.
func (s *RegistryService) CancelTransfer(
	ctx context.Context,
	cmd TransferActionCommand,
) (domain.CharacterTransfer, error) {
	return s.runClosePendingTransfer(ctx, cmd, s.store.CancelTransfer)
}

// RevertGroupTransfer allows strictly the managing GM of non-ARCHIVED Group G
// to restore the latest completed IN_GROUP transfer (LIFO guard) with an audited
// non-explicit rationale and zero biological history rollback (Concept §2.11.3).
func (s *RegistryService) RevertGroupTransfer(
	ctx context.Context,
	cmd RevertGroupTransferCommand,
) (domain.CharacterTransfer, error) {
	if err := s.ensureReady(); err != nil {
		return domain.CharacterTransfer{}, err
	}
	if cmd.GroupID.IsNil() || cmd.TransferID.IsNil() {
		return domain.CharacterTransfer{}, fmt.Errorf("%w: group_id and transfer_id are required", domain.ErrInvalidArgument)
	}
	if cmd.Actor.Role != domain.RoleGameMaster {
		return domain.CharacterTransfer{}, fmt.Errorf("%w: only managing GAME_MASTER may revert IN_GROUP transfers", domain.ErrPermissionDenied)
	}
	safeReason, err := domain.ValidateSafeRationale("reversion_reason", cmd.ReversionReason, domain.MaxAdjustmentReasonRunes, true)
	if err != nil {
		return domain.CharacterTransfer{}, err
	}
	if authErr := s.authorizeGameplayAction(ctx, cmd.Actor, useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_CHARACTER_TRANSFER_REVERT, &cmd.GroupID, &cmd.TransferID, s.requireGMMFA); authErr != nil {
		return domain.CharacterTransfer{}, authErr
	}

	now := s.clock.Now().UTC()
	tr, err := s.store.RevertGroupTransfer(ctx, repository.RevertGroupTransferParams{
		Actor:           cmd.Actor,
		GroupID:         cmd.GroupID,
		TransferID:      cmd.TransferID,
		ReversionReason: safeReason,
		Now:             now,
		ServiceVersion:  s.serviceVersion,
		VerifyRevertAllowed: func(vCtx context.Context, t domain.CharacterTransfer) error {
			dec, gErr := s.authz.AuthorizeAction(vCtx, cmd.Actor, useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_CHARACTER_TRANSFER_REVERT, &cmd.GroupID, &cmd.TransferID, s.requireGMMFA)
			if gErr != nil {
				return gErr
			}
			if !dec.Allowed {
				return fmt.Errorf("%w: managing-GM reversal denied (%s)", domain.ErrPermissionDenied, dec.DenialCode)
			}
			if dec.ResolvedGroupStatus == groupStatusArchived {
				return fmt.Errorf("%w: Group %s is ARCHIVED; transfers are permanently non-reversible", domain.ErrFailedPrecondition, cmd.GroupID)
			}
			return s.verifyActiveGameplayUser(vCtx, t.FromUserID, cmd.Actor.CorrelationID)
		},
		RestoreGroupSeat: func(sCtx context.Context, t domain.CharacterTransfer) error {
			_, sErr := s.groupSeat.TransferGroupCharacterSeat(sCtx, cmd.Actor, cmd.GroupID, t.CharacterID, t.ToUserID, t.FromUserID, t.ID, true)
			return sErr
		},
		RevertedEventBuilder: func(t domain.CharacterTransfer) (*domain.OutboxEvent, error) {
			return buildTransferRevertedOutboxEvent(ctx, t, cmd.Actor.CorrelationID, s.serviceVersion)
		},
	})
	if err != nil {
		return domain.CharacterTransfer{}, err
	}

	s.notifyOutbox()
	return tr, nil
}

// GetTransfer retrieves a single CharacterTransfer authorized strictly for
// from_user_id, to_user_id, or managing GM of transfer.group_id.
func (s *RegistryService) GetTransfer(
	ctx context.Context,
	cmd TransferActionCommand,
) (domain.CharacterTransfer, error) {
	if err := s.ensureReady(); err != nil {
		return domain.CharacterTransfer{}, err
	}
	if cmd.TransferID.IsNil() {
		return domain.CharacterTransfer{}, fmt.Errorf("%w: transfer_id is required", domain.ErrInvalidArgument)
	}
	if authErr := s.authorizeGameplayAction(ctx, cmd.Actor, useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_SHEET_READ_CHARACTER, nil, &cmd.TransferID, false); authErr != nil {
		return domain.CharacterTransfer{}, authErr
	}

	now := s.clock.Now().UTC()
	tr, lazyExpired, err := s.store.GetTransfer(ctx, cmd.TransferID, now, s.serviceVersion, func(t domain.CharacterTransfer) (*domain.OutboxEvent, error) {
		return buildTransferClosedOutboxEvent(ctx, t, now, cmd.Actor.CorrelationID, s.serviceVersion)
	})
	if err != nil {
		return domain.CharacterTransfer{}, err
	}
	if lazyExpired {
		s.notifyOutbox()
	}

	if cmd.Actor.UserID != tr.FromUserID && cmd.Actor.UserID != tr.ToUserID {
		if tr.TransferScope != domain.TransferScopeInGroup || tr.GroupID == nil || cmd.Actor.Role != domain.RoleGameMaster {
			return domain.CharacterTransfer{}, fmt.Errorf("%w: caller is not authorized to inspect transfer %s", domain.ErrPermissionDenied, tr.ID)
		}
		if gmErr := s.authorizeGameplayAction(ctx, cmd.Actor, useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_LINEAGE_READ_GROUP, tr.GroupID, &tr.ID, s.requireGMMFA); gmErr != nil {
			return domain.CharacterTransfer{}, gmErr
		}
	}
	return tr, nil
}

// ListTransfers retrieves cursor-paginated transfers for inbox, outbox, all
// user history, or Group GM supervisory review with lazy expiry finalization.
func (s *RegistryService) ListTransfers(
	ctx context.Context,
	q ListTransfersQuery,
) (repository.ListTransfersResult, error) {
	if err := s.ensureReady(); err != nil {
		return repository.ListTransfersResult{}, err
	}
	scope := q.FilterScope
	if scope == "" {
		scope = domain.TransferFilterAllUser
	}
	if scope == domain.TransferFilterGroupGM {
		if q.GroupID == nil || q.GroupID.IsNil() {
			return repository.ListTransfersResult{}, fmt.Errorf("%w: group_id is required for GROUP_GM transfer filter", domain.ErrInvalidArgument)
		}
		if q.Actor.Role != domain.RoleGameMaster {
			return repository.ListTransfersResult{}, fmt.Errorf("%w: only managing GAME_MASTER may query GROUP_GM transfers", domain.ErrPermissionDenied)
		}
		if gmErr := s.authorizeGameplayAction(ctx, q.Actor, useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_LINEAGE_READ_GROUP, q.GroupID, nil, s.requireGMMFA); gmErr != nil {
			return repository.ListTransfersResult{}, gmErr
		}
	} else {
		if authErr := s.authorizeGameplayAction(ctx, q.Actor, useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_SHEET_READ_CHARACTER, nil, nil, false); authErr != nil {
			return repository.ListTransfersResult{}, authErr
		}
	}

	now := s.clock.Now().UTC()
	res, err := s.store.ListTransfers(ctx, repository.ListTransfersParams{
		Actor:          q.Actor,
		FilterScope:    scope,
		GroupID:        q.GroupID,
		StatusFilter:   q.StatusFilter,
		Cursor:         q.Cursor,
		PageSize:       q.PageSize,
		Now:            now,
		ServiceVersion: s.serviceVersion,
		CancelledEventBuilder: func(t domain.CharacterTransfer) (*domain.OutboxEvent, error) {
			return buildTransferClosedOutboxEvent(ctx, t, now, q.Actor.CorrelationID, s.serviceVersion)
		},
	})
	if err != nil {
		return repository.ListTransfersResult{}, err
	}
	if res.ExpiredCount > 0 {
		s.notifyOutbox()
	}
	return res, nil
}

// SealGroupTransfersIrreversible permanently locks COMPLETED IN_GROUP
// transfers and cancels open PENDING offers when Group G transitions to ARCHIVED.
func (s *RegistryService) SealGroupTransfersIrreversible(
	ctx context.Context,
	cmd SealGroupTransfersCommand,
) (domain.SealGroupTransfersResult, error) {
	if err := s.ensureReady(); err != nil {
		return domain.SealGroupTransfersResult{}, err
	}
	if cmd.GroupID.IsNil() {
		return domain.SealGroupTransfersResult{}, fmt.Errorf("%w: group_id is required", domain.ErrInvalidArgument)
	}
	archivedAt := cmd.ArchivedAt.UTC()
	if archivedAt.IsZero() {
		archivedAt = s.clock.Now().UTC()
	}

	res, err := s.store.SealGroupTransfersIrreversible(ctx, repository.SealGroupTransfersParams{
		GroupID:        cmd.GroupID,
		ArchivedAt:     archivedAt,
		ServiceVersion: s.serviceVersion,
		CancelledEventBuilder: func(t domain.CharacterTransfer) (*domain.OutboxEvent, error) {
			return buildTransferClosedOutboxEvent(ctx, t, archivedAt, cmd.CorrelationID, s.serviceVersion)
		},
		SealedEventBuilder: func(gid uuid.UUID, sealedCount, cancelledCount int32, sealedAt time.Time) (*domain.OutboxEvent, error) {
			return buildTransferSealedIrreversibleOutboxEvent(ctx, gid, sealedCount, cancelledCount, sealedAt, cmd.CorrelationID, s.serviceVersion)
		},
	})
	if err != nil {
		return domain.SealGroupTransfersResult{}, err
	}
	if res.SealedTransferCount > 0 || res.CancelledPendingCount > 0 {
		s.notifyOutbox()
	}
	return res, nil
}

func (s *RegistryService) verifyActiveGameplayUser(
	ctx context.Context,
	userID uuid.UUID,
	corrID uuid.CorrelationID,
) error {
	dec, err := s.authz.AuthorizeAction(ctx, domain.Actor{
		UserID:        userID,
		Role:          domain.RolePlayer,
		CorrelationID: corrID,
	}, useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_CHARACTER_TRANSFER_MUTATE, nil, nil, false)
	if err != nil {
		return err
	}
	if !dec.Allowed {
		if dec.ResolvedRole == domain.RoleScientist || dec.ResolvedRole == domain.RoleSystemAdmin {
			return fmt.Errorf("%w: role %s cannot hold or transfer characters (%s)", domain.ErrPermissionDenied, dec.ResolvedRole, dec.DenialCode)
		}
		return fmt.Errorf("%w: user %s is ineligible for character transfers (%s)", domain.ErrFailedPrecondition, userID, dec.DenialCode)
	}
	return nil
}

func (s *RegistryService) resolveTransferGroupContext(
	ctx context.Context,
	identity domain.CharacterIdentity,
	activeParts []domain.GroupParticipation,
	corrID uuid.CorrelationID,
) (repository.TransferGroupContext, bool, func(uuid.UUID) bool, error) {
	statusCache := make(map[uuid.UUID]string)
	lookupGroupStatus := func(gid uuid.UUID) (string, error) {
		if cached, ok := statusCache[gid]; ok {
			return cached, nil
		}
		actorID := uuid.Nil
		if identity.OwnerUserID != nil {
			actorID = *identity.OwnerUserID
		}
		dec, err := s.authz.AuthorizeAction(ctx, domain.Actor{
			UserID:        actorID,
			Role:          domain.RolePlayer,
			CorrelationID: corrID,
		}, useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_CHARACTER_TRANSFER_MUTATE, &gid, &identity.ID, false)
		if err != nil {
			return "", err
		}
		statusCache[gid] = dec.ResolvedGroupStatus
		return dec.ResolvedGroupStatus, nil
	}

	activeNonArchived := make(map[uuid.UUID]bool) // value indicates active PC seat
	for _, gp := range activeParts {
		st, err := lookupGroupStatus(gp.GroupID)
		if err != nil {
			return repository.TransferGroupContext{}, false, nil, err
		}
		if st == groupStatusArchived || st == "" {
			continue
		}
		isPC := gp.ParticipationRole == domain.ParticipationRolePlayerCharacter
		if prev, exists := activeNonArchived[gp.GroupID]; exists {
			activeNonArchived[gp.GroupID] = prev || isPC
		} else {
			activeNonArchived[gp.GroupID] = isPC
		}
	}

	if identity.OriginGroupID != nil && !identity.OriginGroupID.IsNil() && identity.CreationSource == domain.CreationSourceConception {
		st, err := lookupGroupStatus(*identity.OriginGroupID)
		if err != nil {
			return repository.TransferGroupContext{}, false, nil, err
		}
		if st != groupStatusArchived && st != "" {
			if _, exists := activeNonArchived[*identity.OriginGroupID]; !exists {
				activeNonArchived[*identity.OriginGroupID] = false
			}
		}
	}

	if identity.OwnerUserID != nil && !identity.OwnerUserID.IsNil() {
		ownerActor := domain.Actor{
			UserID:        *identity.OwnerUserID,
			Role:          domain.RolePlayer,
			CorrelationID: corrID,
		}
		lobbyGroups, lErr := s.groupSeat.ResolveOwnerLobbyGroups(ctx, ownerActor, identity.ID)
		if lErr != nil {
			return repository.TransferGroupContext{}, false, nil, lErr
		}
		for _, gid := range lobbyGroups {
			st, err := lookupGroupStatus(gid)
			if err != nil {
				return repository.TransferGroupContext{}, false, nil, err
			}
			if st == groupStatusLobby || (st != groupStatusArchived && st != "") {
				activeNonArchived[gid] = true
			}
		}
	}

	isGroupArchivedFn := func(gid uuid.UUID) bool {
		return statusCache[gid] == groupStatusArchived
	}

	if len(activeNonArchived) > 1 {
		return repository.TransferGroupContext{}, false, isGroupArchivedFn, fmt.Errorf("%w: character concurrently active in multiple non-ARCHIVED groups cannot be transferred", domain.ErrFailedPrecondition)
	}
	if len(activeNonArchived) == 1 {
		var onlyGID uuid.UUID
		var isActivePC bool
		for gid, pc := range activeNonArchived {
			onlyGID = gid
			isActivePC = pc
		}
		st := statusCache[onlyGID]
		pausedActivePC := isActivePC && st == groupStatusPausedNoGM
		gidCopy := onlyGID
		return repository.TransferGroupContext{
			Scope:   domain.TransferScopeInGroup,
			GroupID: &gidCopy,
		}, pausedActivePC, isGroupArchivedFn, nil
	}

	return repository.TransferGroupContext{
		Scope: domain.TransferScopeOutsideGroup,
	}, false, isGroupArchivedFn, nil
}
