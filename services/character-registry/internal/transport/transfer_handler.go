// SPDX-License-Identifier: BSD-3-Clause

package transport

import (
	"context"
	"fmt"

	characterv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/character/v1"
	commonv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/common/v1"
	"github.com/ladrost/princesspink/services/character-registry/internal/domain"
	"github.com/ladrost/princesspink/services/character-registry/internal/service"
)

// transferHandler implements [characterv1.CharacterTransferServiceServer].
type transferHandler struct {
	characterv1.UnimplementedCharacterTransferServiceServer
	svc *service.RegistryService
}

func newTransferHandler(svc *service.RegistryService) (*transferHandler, error) {
	if svc == nil {
		return nil, fmt.Errorf("%w: registry service is nil", domain.ErrInvalidArgument)
	}
	return &transferHandler{svc: svc}, nil
}

// InitiateTransfer starts an asynchronous GIFT or REQUEST offer with 7d UTC expiry.
func (h *transferHandler) InitiateTransfer(
	ctx context.Context,
	req *characterv1.InitiateTransferRequest,
) (*characterv1.InitiateTransferResponse, error) {
	if req == nil {
		return nil, mapDomainError(fmt.Errorf("%w: request is nil", domain.ErrInvalidArgument))
	}
	actor, err := parseRequiredActor(req.GetActor())
	if err != nil {
		return nil, mapDomainError(err)
	}
	charID, err := parseRequiredUUID("character_id", req.GetCharacterId())
	if err != nil {
		return nil, mapDomainError(err)
	}
	counterpartyID, err := parseRequiredUUID("counterparty_user_id", req.GetCounterpartyUserId())
	if err != nil {
		return nil, mapDomainError(err)
	}
	tType, err := fromProtoTransferType(req.GetTransferType())
	if err != nil {
		return nil, mapDomainError(err)
	}

	tr, err := h.svc.InitiateTransfer(ctx, service.InitiateTransferCommand{
		Actor:              actor,
		CharacterID:        charID,
		TransferType:       tType,
		CounterpartyUserID: counterpartyID,
		Note:               req.GetNote(),
	})
	if err != nil {
		return nil, mapDomainError(err)
	}

	return &characterv1.InitiateTransferResponse{
		Transfer:       toProtoCharacterTransfer(tr),
		ServiceVersion: h.svc.ServiceVersion(),
	}, nil
}

func parseTransferActionCommand(
	req interface {
		GetActor() *commonv1.ActorContext
		GetTransferId() *commonv1.Uuid
	},
) (service.TransferActionCommand, error) {
	actor, err := parseRequiredActor(req.GetActor())
	if err != nil {
		return service.TransferActionCommand{}, err
	}
	transferID, err := parseRequiredUUID("transfer_id", req.GetTransferId())
	if err != nil {
		return service.TransferActionCommand{}, err
	}
	return service.TransferActionCommand{
		Actor:      actor,
		TransferID: transferID,
	}, nil
}

func (h *transferHandler) runTransferAction(
	ctx context.Context,
	req interface {
		GetActor() *commonv1.ActorContext
		GetTransferId() *commonv1.Uuid
	},
	call func(context.Context, service.TransferActionCommand) (domain.CharacterTransfer, error),
) (*characterv1.CharacterTransfer, string, error) {
	cmd, err := parseTransferActionCommand(req)
	if err != nil {
		return nil, "", mapDomainError(err)
	}
	tr, err := call(ctx, cmd)
	if err != nil {
		return nil, "", mapDomainError(err)
	}
	return toProtoCharacterTransfer(tr), h.svc.ServiceVersion(), nil
}

// AcceptTransfer completes dual explicit acceptance prior to expires_at.
func (h *transferHandler) AcceptTransfer(
	ctx context.Context,
	req *characterv1.AcceptTransferRequest,
) (*characterv1.AcceptTransferResponse, error) {
	if req == nil {
		return nil, mapDomainError(fmt.Errorf("%w: request is nil", domain.ErrInvalidArgument))
	}
	base, err := parseTransferActionCommand(req)
	if err != nil {
		return nil, mapDomainError(err)
	}
	expScope, err := fromProtoOptionalTransferScope(req.GetExpectedTransferScope())
	if err != nil {
		return nil, mapDomainError(err)
	}

	tr, err := h.svc.AcceptTransfer(ctx, service.AcceptTransferCommand{
		Actor:         base.Actor,
		TransferID:    base.TransferID,
		ExpectedScope: expScope,
	})
	if err != nil {
		return nil, mapDomainError(err)
	}

	return &characterv1.AcceptTransferResponse{
		Transfer:       toProtoCharacterTransfer(tr),
		ServiceVersion: h.svc.ServiceVersion(),
	}, nil
}

// DeclineTransfer allows the counterparty to reject an open PENDING transfer.
func (h *transferHandler) DeclineTransfer(
	ctx context.Context,
	req *characterv1.DeclineTransferRequest,
) (*characterv1.DeclineTransferResponse, error) {
	if req == nil {
		return nil, mapDomainError(fmt.Errorf("%w: request is nil", domain.ErrInvalidArgument))
	}
	tr, ver, err := h.runTransferAction(ctx, req, h.svc.DeclineTransfer)
	if err != nil {
		return nil, err
	}
	return &characterv1.DeclineTransferResponse{Transfer: tr, ServiceVersion: ver}, nil
}

// ProlongTransfer allows strictly initiator_user_id to extend an open offer by
// +7 UTC days up to 3 times.
func (h *transferHandler) ProlongTransfer(
	ctx context.Context,
	req *characterv1.ProlongTransferRequest,
) (*characterv1.ProlongTransferResponse, error) {
	if req == nil {
		return nil, mapDomainError(fmt.Errorf("%w: request is nil", domain.ErrInvalidArgument))
	}
	tr, ver, err := h.runTransferAction(ctx, req, h.svc.ProlongTransfer)
	if err != nil {
		return nil, err
	}
	return &characterv1.ProlongTransferResponse{Transfer: tr, ServiceVersion: ver}, nil
}

// CancelTransfer allows strictly initiator_user_id to withdraw an open offer.
func (h *transferHandler) CancelTransfer(
	ctx context.Context,
	req *characterv1.CancelTransferRequest,
) (*characterv1.CancelTransferResponse, error) {
	if req == nil {
		return nil, mapDomainError(fmt.Errorf("%w: request is nil", domain.ErrInvalidArgument))
	}
	tr, ver, err := h.runTransferAction(ctx, req, h.svc.CancelTransfer)
	if err != nil {
		return nil, err
	}
	return &characterv1.CancelTransferResponse{Transfer: tr, ServiceVersion: ver}, nil
}

// RevertGroupTransfer allows strictly the managing GM of non-ARCHIVED Group G
// to restore the latest completed IN_GROUP transfer (LIFO guard).
func (h *transferHandler) RevertGroupTransfer(
	ctx context.Context,
	req *characterv1.RevertGroupTransferRequest,
) (*characterv1.RevertGroupTransferResponse, error) {
	if req == nil {
		return nil, mapDomainError(fmt.Errorf("%w: request is nil", domain.ErrInvalidArgument))
	}
	actor, err := parseRequiredActor(req.GetActor())
	if err != nil {
		return nil, mapDomainError(err)
	}
	groupID, err := parseRequiredUUID("group_id", req.GetGroupId())
	if err != nil {
		return nil, mapDomainError(err)
	}
	transferID, err := parseRequiredUUID("transfer_id", req.GetTransferId())
	if err != nil {
		return nil, mapDomainError(err)
	}

	tr, err := h.svc.RevertGroupTransfer(ctx, service.RevertGroupTransferCommand{
		Actor:           actor,
		GroupID:         groupID,
		TransferID:      transferID,
		ReversionReason: req.GetReversionReason(),
	})
	if err != nil {
		return nil, mapDomainError(err)
	}

	return &characterv1.RevertGroupTransferResponse{
		Transfer:       toProtoCharacterTransfer(tr),
		ServiceVersion: h.svc.ServiceVersion(),
	}, nil
}

// GetTransfer retrieves a single CharacterTransfer authorized for parties or Group GM.
func (h *transferHandler) GetTransfer(
	ctx context.Context,
	req *characterv1.GetTransferRequest,
) (*characterv1.GetTransferResponse, error) {
	if req == nil {
		return nil, mapDomainError(fmt.Errorf("%w: request is nil", domain.ErrInvalidArgument))
	}
	tr, ver, err := h.runTransferAction(ctx, req, h.svc.GetTransfer)
	if err != nil {
		return nil, err
	}
	return &characterv1.GetTransferResponse{Transfer: tr, ServiceVersion: ver}, nil
}

// ListTransfers retrieves cursor-paginated transfers with lazy expiration.
func (h *transferHandler) ListTransfers(
	ctx context.Context,
	req *characterv1.ListTransfersRequest,
) (*characterv1.ListTransfersResponse, error) {
	if req == nil {
		return nil, mapDomainError(fmt.Errorf("%w: request is nil", domain.ErrInvalidArgument))
	}
	actor, err := parseRequiredActor(req.GetActor())
	if err != nil {
		return nil, mapDomainError(err)
	}
	groupID, err := parseOptionalUUID("group_id", req.GetGroupId())
	if err != nil {
		return nil, mapDomainError(err)
	}
	filterScope, err := fromProtoTransferFilterScope(req.GetFilterScope())
	if err != nil {
		return nil, mapDomainError(err)
	}
	statusFilter, err := fromProtoOptionalTransferStatus(req.GetStatusFilter())
	if err != nil {
		return nil, mapDomainError(err)
	}

	res, err := h.svc.ListTransfers(ctx, service.ListTransfersQuery{
		Actor:        actor,
		FilterScope:  filterScope,
		GroupID:      groupID,
		StatusFilter: statusFilter,
		Cursor:       req.GetPage().GetCursor(),
		PageSize:     int(req.GetPage().GetPageSize()),
	})
	if err != nil {
		return nil, mapDomainError(err)
	}

	items := make([]*characterv1.CharacterTransfer, 0, len(res.Transfers))
	for _, tr := range res.Transfers {
		items = append(items, toProtoCharacterTransfer(tr))
	}
	return &characterv1.ListTransfersResponse{
		Transfers:      items,
		PageInfo:       toProtoPageInfo(res.NextCursor, res.HasMore),
		ServiceVersion: h.svc.ServiceVersion(),
	}, nil
}
