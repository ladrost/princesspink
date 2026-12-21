// SPDX-License-Identifier: BSD-3-Clause

package service

import (
	"context"
	"fmt"

	useradminv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/useradmin/v1"
	"github.com/ladrost/princesspink/services/character-registry/internal/domain"
	"github.com/ladrost/princesspink/services/character-registry/internal/repository"
)

// GetCharacterLineageTree returns the bounded deduplicated DAG centered on an
// owned focal character, redacting every non-owned relative strictly to 3
// fields via [domain.RedactedLineageNode] (Concept §2.12).
func (s *RegistryService) GetCharacterLineageTree(
	ctx context.Context,
	q GetCharacterLineageTreeQuery,
) (domain.LineageTreeResult, error) {
	if err := s.ensureReady(); err != nil {
		return domain.LineageTreeResult{}, err
	}
	if q.FocalCharacterID.IsNil() {
		return domain.LineageTreeResult{}, fmt.Errorf("%w: focal_character_id is required", domain.ErrInvalidArgument)
	}
	ancDepth, descDepth, maxNodes, err := domain.NormalizeLineageBounds(q.AncestorDepth, q.DescendantDepth, q.MaxNodes)
	if err != nil {
		return domain.LineageTreeResult{}, err
	}
	if err := s.authorizeGameplayAction(ctx, q.Actor, useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_LINEAGE_READ_OWNED, nil, &q.FocalCharacterID, false); err != nil {
		return domain.LineageTreeResult{}, err
	}

	mode := q.DiscoveryMode
	if mode == "" {
		mode = domain.DiscoveryModeRealisticFog
	}

	return s.store.GetCharacterLineageTree(ctx, repository.GetCharacterLineageTreeParams{
		ViewerUserID:     q.Actor.UserID,
		FocalCharacterID: q.FocalCharacterID,
		AncestorDepth:    ancDepth,
		DescendantDepth:  descDepth,
		IncludeSiblings:  q.IncludeSiblings,
		MaxNodes:         maxNodes,
		DiscoveryMode:    mode,
	})
}

// GetGroupLineageTree returns a managing GM's bounded Group-scoped pedigree DAG
// while strictly redacting external non-Group non-owned relatives to 3 fields.
func (s *RegistryService) GetGroupLineageTree(
	ctx context.Context,
	q GetGroupLineageTreeQuery,
) (domain.GroupLineageTreeResult, error) {
	if err := s.ensureReady(); err != nil {
		return domain.GroupLineageTreeResult{}, err
	}
	if q.GroupID.IsNil() {
		return domain.GroupLineageTreeResult{}, fmt.Errorf("%w: group_id is required", domain.ErrInvalidArgument)
	}
	if q.Actor.Role != domain.RoleGameMaster {
		return domain.GroupLineageTreeResult{}, fmt.Errorf("%w: only managing GAME_MASTER may inspect Group lineage trees", domain.ErrPermissionDenied)
	}
	_, maxDepth, maxNodes, err := domain.NormalizeLineageBounds(q.MaxDepth, q.MaxDepth, q.MaxNodes)
	if err != nil {
		return domain.GroupLineageTreeResult{}, err
	}
	if err := s.authorizeGameplayAction(ctx, q.Actor, useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_LINEAGE_READ_GROUP, &q.GroupID, q.FocalCharacterID, s.requireGMMFA); err != nil {
		return domain.GroupLineageTreeResult{}, err
	}

	return s.store.GetGroupLineageTree(ctx, repository.GetGroupLineageTreeParams{
		ViewerUserID:     q.Actor.UserID,
		GroupID:          q.GroupID,
		FocalCharacterID: q.FocalCharacterID,
		MaxDepth:         maxDepth,
		MaxNodes:         maxNodes,
	})
}

// ExpandLineageBranch progressively fetches deeper ancestor or descendant
// slices from an owned frontier node within focal_character_id's pedigree.
func (s *RegistryService) ExpandLineageBranch(
	ctx context.Context,
	q ExpandLineageBranchQuery,
) (domain.ExpandLineageBranchResult, error) {
	if err := s.ensureReady(); err != nil {
		return domain.ExpandLineageBranchResult{}, err
	}
	if q.FocalCharacterID.IsNil() || q.AnchorCharacterID.IsNil() {
		return domain.ExpandLineageBranchResult{}, fmt.Errorf("%w: focal_character_id and anchor_character_id are required", domain.ErrInvalidArgument)
	}
	if q.Direction != domain.LineageDirectionAncestors && q.Direction != domain.LineageDirectionDescendants {
		return domain.ExpandLineageBranchResult{}, fmt.Errorf("%w: direction must be ANCESTORS or DESCENDANTS", domain.ErrInvalidArgument)
	}
	_, addDepth, maxNodes, err := domain.NormalizeLineageBounds(0, q.AdditionalDepth, q.MaxNodes)
	if err != nil {
		return domain.ExpandLineageBranchResult{}, err
	}
	if err := s.authorizeGameplayAction(ctx, q.Actor, useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_LINEAGE_READ_OWNED, nil, &q.AnchorCharacterID, false); err != nil {
		return domain.ExpandLineageBranchResult{}, err
	}

	mode := q.DiscoveryMode
	if mode == "" {
		mode = domain.DiscoveryModeRealisticFog
	}

	return s.store.ExpandLineageBranch(ctx, repository.ExpandLineageBranchParams{
		ViewerUserID:      q.Actor.UserID,
		FocalCharacterID:  q.FocalCharacterID,
		AnchorCharacterID: q.AnchorCharacterID,
		Direction:         q.Direction,
		AdditionalDepth:   addDepth,
		MaxNodes:          maxNodes,
		DiscoveryMode:     mode,
	})
}

// ListCharacterChildren lists cursor-paginated biological children paired with
// co-parent references projected strictly via [domain.LineageNode].
func (s *RegistryService) ListCharacterChildren(
	ctx context.Context,
	q ListCharacterChildrenQuery,
) (ListCharacterChildrenResult, error) {
	if err := s.ensureReady(); err != nil {
		return ListCharacterChildrenResult{}, err
	}
	if q.ParentCharacterID.IsNil() {
		return ListCharacterChildrenResult{}, fmt.Errorf("%w: parent_character_id is required", domain.ErrInvalidArgument)
	}
	if err := s.authorizeGameplayAction(ctx, q.Actor, useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_LINEAGE_READ_OWNED, nil, &q.ParentCharacterID, false); err != nil {
		return ListCharacterChildrenResult{}, err
	}

	mode := q.DiscoveryMode
	if mode == "" {
		mode = domain.DiscoveryModeRealisticFog
	}

	children, nextCursor, hasMore, err := s.store.ListCharacterChildren(ctx, repository.ListCharacterChildrenParams{
		ViewerUserID:      q.Actor.UserID,
		ParentCharacterID: q.ParentCharacterID,
		DiscoveryMode:     mode,
		Cursor:            q.Cursor,
		PageSize:          q.PageSize,
	})
	if err != nil {
		return ListCharacterChildrenResult{}, err
	}
	return ListCharacterChildrenResult{
		Children:   children,
		NextCursor: nextCursor,
		HasMore:    hasMore,
	}, nil
}

// ListPlayerLineageRoots returns cursor-paginated owned dynasty root characters
// for /sheets/lineage.
func (s *RegistryService) ListPlayerLineageRoots(
	ctx context.Context,
	q ListPlayerLineageRootsQuery,
) (ListPlayerLineageRootsResult, error) {
	if err := s.ensureReady(); err != nil {
		return ListPlayerLineageRootsResult{}, err
	}
	if err := s.authorizeGameplayAction(ctx, q.Actor, useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_LINEAGE_READ_OWNED, nil, nil, false); err != nil {
		return ListPlayerLineageRootsResult{}, err
	}

	roots, nextCursor, hasMore, err := s.store.ListPlayerLineageRoots(ctx, q.Actor.UserID, q.Cursor, q.PageSize)
	if err != nil {
		return ListPlayerLineageRootsResult{}, err
	}
	return ListPlayerLineageRootsResult{
		Roots:      roots,
		NextCursor: nextCursor,
		HasMore:    hasMore,
	}, nil
}
