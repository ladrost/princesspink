// SPDX-License-Identifier: BSD-3-Clause

package transport

import (
	"context"
	"fmt"

	characterv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/character/v1"
	"github.com/ladrost/princesspink/services/character-registry/internal/domain"
	"github.com/ladrost/princesspink/services/character-registry/internal/service"
)

// lineageHandler implements [characterv1.LineageServiceServer].
type lineageHandler struct {
	characterv1.UnimplementedLineageServiceServer
	svc *service.RegistryService
}

func newLineageHandler(svc *service.RegistryService) (*lineageHandler, error) {
	if svc == nil {
		return nil, fmt.Errorf("%w: registry service is nil", domain.ErrInvalidArgument)
	}
	return &lineageHandler{svc: svc}, nil
}

// GetCharacterLineageTree returns bounded PostgreSQL 19+ pedigree traversal
// centered on an owned character, strictly projecting non-owned relatives to
// 3-field RedactedLineageNode.
func (h *lineageHandler) GetCharacterLineageTree(
	ctx context.Context,
	req *characterv1.GetCharacterLineageTreeRequest,
) (*characterv1.GetCharacterLineageTreeResponse, error) {
	if req == nil {
		return nil, mapDomainError(fmt.Errorf("%w: request is nil", domain.ErrInvalidArgument))
	}
	actor, err := parseRequiredActor(req.GetActor())
	if err != nil {
		return nil, mapDomainError(err)
	}
	focalID, err := parseRequiredUUID("focal_character_id", req.GetFocalCharacterId())
	if err != nil {
		return nil, mapDomainError(err)
	}

	res, err := h.svc.GetCharacterLineageTree(ctx, service.GetCharacterLineageTreeQuery{
		Actor:            actor,
		FocalCharacterID: focalID,
		AncestorDepth:    int(req.GetAncestorDepth()),
		DescendantDepth:  int(req.GetDescendantDepth()),
		IncludeSiblings:  req.GetIncludeSiblings(),
		MaxNodes:         int(req.GetMaxNodes()),
		DiscoveryMode:    fromProtoDiscoveryMode(req.GetDiscoveryMode()),
	})
	if err != nil {
		return nil, mapDomainError(err)
	}

	return &characterv1.GetCharacterLineageTreeResponse{
		FocalNode:          toProtoLineageNode(domain.LineageNode{Owned: &res.FocalNode}),
		Nodes:              toProtoLineageNodes(res.Nodes),
		Edges:              toProtoLineageEdges(res.Edges),
		HasMoreAncestors:   res.HasMoreAncestors,
		HasMoreDescendants: res.HasMoreDescendants,
		GenerationDepth:    res.GenerationDepth,
		ServiceVersion:     h.svc.ServiceVersion(),
	}, nil
}

// GetGroupLineageTree returns a managing GM's bounded Group-scoped pedigree
// tree with external non-Group non-owned relatives redacted strictly to 3 fields.
func (h *lineageHandler) GetGroupLineageTree(
	ctx context.Context,
	req *characterv1.GetGroupLineageTreeRequest,
) (*characterv1.GetGroupLineageTreeResponse, error) {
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
	focalID, err := parseOptionalUUID("focal_character_id", req.GetFocalCharacterId())
	if err != nil {
		return nil, mapDomainError(err)
	}

	res, err := h.svc.GetGroupLineageTree(ctx, service.GetGroupLineageTreeQuery{
		Actor:            actor,
		GroupID:          groupID,
		FocalCharacterID: focalID,
		MaxDepth:         int(req.GetMaxDepth()),
		MaxNodes:         int(req.GetMaxNodes()),
	})
	if err != nil {
		return nil, mapDomainError(err)
	}

	return &characterv1.GetGroupLineageTreeResponse{
		GroupId:        toProtoUUID(res.GroupID),
		Nodes:          toProtoLineageNodes(res.Nodes),
		Edges:          toProtoLineageEdges(res.Edges),
		HasMore:        res.HasMore,
		ServiceVersion: h.svc.ServiceVersion(),
	}, nil
}

// ExpandLineageBranch progressively loads deeper ancestors or descendants from
// an owned anchor character within focal_character_id's pedigree.
func (h *lineageHandler) ExpandLineageBranch(
	ctx context.Context,
	req *characterv1.ExpandLineageBranchRequest,
) (*characterv1.ExpandLineageBranchResponse, error) {
	if req == nil {
		return nil, mapDomainError(fmt.Errorf("%w: request is nil", domain.ErrInvalidArgument))
	}
	actor, err := parseRequiredActor(req.GetActor())
	if err != nil {
		return nil, mapDomainError(err)
	}
	focalID, err := parseRequiredUUID("focal_character_id", req.GetFocalCharacterId())
	if err != nil {
		return nil, mapDomainError(err)
	}
	anchorID, err := parseRequiredUUID("anchor_character_id", req.GetAnchorCharacterId())
	if err != nil {
		return nil, mapDomainError(err)
	}
	dir, err := fromProtoLineageDirection(req.GetDirection())
	if err != nil {
		return nil, mapDomainError(err)
	}

	res, err := h.svc.ExpandLineageBranch(ctx, service.ExpandLineageBranchQuery{
		Actor:             actor,
		FocalCharacterID:  focalID,
		AnchorCharacterID: anchorID,
		Direction:         dir,
		AdditionalDepth:   int(req.GetAdditionalDepth()),
		MaxNodes:          int(req.GetMaxNodes()),
		DiscoveryMode:     fromProtoDiscoveryMode(req.GetDiscoveryMode()),
	})
	if err != nil {
		return nil, mapDomainError(err)
	}

	return &characterv1.ExpandLineageBranchResponse{
		Nodes:          toProtoLineageNodes(res.Nodes),
		Edges:          toProtoLineageEdges(res.Edges),
		HasMore:        res.HasMore,
		ServiceVersion: h.svc.ServiceVersion(),
	}, nil
}

// ListCharacterChildren lists cursor-paginated direct children paired with
// co-parent references projected strictly via LineageNode.
func (h *lineageHandler) ListCharacterChildren(
	ctx context.Context,
	req *characterv1.ListCharacterChildrenRequest,
) (*characterv1.ListCharacterChildrenResponse, error) {
	if req == nil {
		return nil, mapDomainError(fmt.Errorf("%w: request is nil", domain.ErrInvalidArgument))
	}
	actor, err := parseRequiredActor(req.GetActor())
	if err != nil {
		return nil, mapDomainError(err)
	}
	parentID, err := parseRequiredUUID("parent_character_id", req.GetParentCharacterId())
	if err != nil {
		return nil, mapDomainError(err)
	}

	res, err := h.svc.ListCharacterChildren(ctx, service.ListCharacterChildrenQuery{
		Actor:             actor,
		ParentCharacterID: parentID,
		DiscoveryMode:     fromProtoDiscoveryMode(req.GetDiscoveryMode()),
		Cursor:            req.GetPage().GetCursor(),
		PageSize:          int(req.GetPage().GetPageSize()),
	})
	if err != nil {
		return nil, mapDomainError(err)
	}

	children := make([]*characterv1.ChildWithCoparent, 0, len(res.Children))
	for _, c := range res.Children {
		item := &characterv1.ChildWithCoparent{
			Child:        toProtoLineageNode(c.Child),
			TwinCohortId: toProtoUUIDPtr(c.TwinCohortID),
		}
		if c.Coparent != nil {
			item.Coparent = toProtoLineageNode(*c.Coparent)
		}
		children = append(children, item)
	}
	return &characterv1.ListCharacterChildrenResponse{
		Children:       children,
		PageInfo:       toProtoPageInfo(res.NextCursor, res.HasMore),
		ServiceVersion: h.svc.ServiceVersion(),
	}, nil
}

// ListPlayerLineageRoots lists owned dynasty root characters for /sheets/lineage.
func (h *lineageHandler) ListPlayerLineageRoots(
	ctx context.Context,
	req *characterv1.ListPlayerLineageRootsRequest,
) (*characterv1.ListPlayerLineageRootsResponse, error) {
	if req == nil {
		return nil, mapDomainError(fmt.Errorf("%w: request is nil", domain.ErrInvalidArgument))
	}
	actor, err := parseRequiredActor(req.GetActor())
	if err != nil {
		return nil, mapDomainError(err)
	}

	res, err := h.svc.ListPlayerLineageRoots(ctx, service.ListPlayerLineageRootsQuery{
		Actor:    actor,
		Cursor:   req.GetPage().GetCursor(),
		PageSize: int(req.GetPage().GetPageSize()),
	})
	if err != nil {
		return nil, mapDomainError(err)
	}

	roots := make([]*characterv1.OwnedLineageNode, 0, len(res.Roots))
	for _, r := range res.Roots {
		roots = append(roots, toProtoOwnedLineageNode(r))
	}
	return &characterv1.ListPlayerLineageRootsResponse{
		Roots:          roots,
		PageInfo:       toProtoPageInfo(res.NextCursor, res.HasMore),
		ServiceVersion: h.svc.ServiceVersion(),
	}, nil
}
